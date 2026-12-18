package idempotency

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aboronilov/go-payments/internal/platform/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	TTL   = 24 * time.Hour
	lease = time.Minute
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Run(ctx context.Context, k Key, work func(tx pgx.Tx) (Response, error)) (Response, error) {
	resp, err := s.claim(ctx, k)
	if err != nil || resp.Replayed {
		return resp, err
	}

	err = postgres.Retry(ctx, func() error {
		var err error
		resp, err = s.attempt(ctx, k, work)
		return err
	})

	if err != nil {
		s.release(ctx, k)
		return Response{}, err
	}

	return resp, nil
}

func (s *Store) claim(ctx context.Context, k Key) (Response, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Response{}, fmt.Errorf("claim key: %w", err)
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_keys (scope, key, fingerprint, expires_at)
		VALUES ($1, $2, $3, now() + $4::interval)
		ON CONFLICT (scope, key) DO NOTHING
	`, k.Scope, k.Value, k.Fingerprint, TTL)
	if err != nil {
		return Response{}, fmt.Errorf("claim key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// the key exists: lock its row and look at it
		if resp, err := s.existing(ctx, tx, k); resp.Replayed || err != nil {
			return resp, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Response{}, fmt.Errorf("claim key on commit: %w", err)
	}

	return Response{}, nil
}

func (s *Store) existing(ctx context.Context, tx pgx.Tx, k Key) (Response, error) {
	var (
		fingerprint, body []byte
		status            string
		code              *int
		abandoned         bool
	)

	err := tx.QueryRow(ctx, `
		SELECT fingerpint, response_code, response_body, locked_at<now() - $3::interval
		FROM idempotency_keys
		WHERE scope = $1 AND key = $2
		FOR UPDATE
	`, k.Scope, k.Value, lease).Scan(&fingerprint, &status, &code, &body, &abandoned)
	if errors.Is(err, pgx.ErrNoRows) {
		return Response{}, ErrInProgress
	}
	if err != nil {
		return Response{}, fmt.Errorf("get key: %w", err)
	}

	switch {
	case !bytes.Equal(fingerprint, k.Fingerprint):
		return Response{}, ErrKeyReused
	case status == "completed":
		return Response{Status: *code, Body: body, Replayed: true}, nil
	case !abandoned:
		return Response{}, ErrInProgress
	}

	_, err = tx.Exec(ctx, `
		UPDATE idempotency_keys SET locked_at = now()
		WHERE scope = $1 AND key = $2,
	`, k.Scope, k.Value)
	if err != nil {
		return Response{}, fmt.Errorf("take over key: %w", err)
	}

	return Response{}, nil
}

func (s *Store) attempt(ctx context.Context, k Key, work func(tx pgx.Tx) (Response, error)) (Response, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Response{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	resp, err := work(tx)
	if err != nil {
		return Response{}, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE idempotency_keys 
		SET status = 'completed', response_code = $3, response_body = $4, completed_at = NOW()
		WHERE scope = $1 AND key = $2 AND status = 'in_progress'
	`, k.Scope, k.Value, resp.Status, resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("complete key: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return Response{}, ErrInProgress
	}
	if err := tx.Commit(ctx); err != nil {
		return Response{}, fmt.Errorf("commit: %w", err)
	}

	return resp, nil
}

func (s *Store) release(ctx context.Context, k Key) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	_, err := s.pool.Exec(ctx, `
		DELETE FROM idempotency_keys
		WHERE scope = $1 AND key = $2 AND status = 'in_progress'
	`, k.Scope, k.Value)
	if err != nil {
		slog.WarnContext(ctx, "release idempotency key", "err", err)
	}
}

func (s *Store) Cleanup(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		tag, err := s.pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE expires_at < now()`)
		if err != nil {
			slog.WarnContext(ctx, "delete expired keys", "err", err)
			continue
		}
		slog.InfoContext(ctx, "deleted expired keys", "count", tag.RowsAffected())
	}
}
