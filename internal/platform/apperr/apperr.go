package apperr

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

// shared errors for all the services
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type ValidationError struct {
	Fields map[string]string
}

func (v *ValidationError) Add(field, problem string) {
	if v.Fields == nil {
		v.Fields = make(map[string]string)
	}
	v.Fields[field] = problem
}

func (v *ValidationError) Err() error {
	if len(v.Fields) == 0 {
		return nil
	}

	return v
}

func (v *ValidationError) Error() string {
	if len(v.Fields) == 0 {
		return "invalid input"
	}
	fields := slices.Sorted(maps.Keys(v.Fields))
	return "invalid input: " + strings.Join(fields, ", ")
}

type RuleError struct {
	Code    string
	Message string
}

func NewRule(code, message string) *RuleError {
	return &RuleError{Code: code, Message: message}
}

func (e *RuleError) Error() string {
	return e.Message
}
