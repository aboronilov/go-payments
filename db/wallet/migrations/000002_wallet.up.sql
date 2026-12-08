BEGIN;

CREATE TYPE account_kind AS ENUM ('wallet', 'system');

ALTER TABLE accounts ADD COLUMN kind account_kind NOT NULL DEFAULT 'wallet';
UPDATE accounts SET kind = 'system' WHERE owner_id IS NULL;
ALTER TABLE accounts ALTER COLUMN kind DROP DEFAULT;

-- wallets always have an owner, system accounts never do
ALTER TABLE accounts ADD CONSTRAINT account_kind_owner_check
    CHECK ((kind = 'wallet') = (owner_id IS NOT NULL));

-- one wallet per owner and currency | one system per name and currency
CREATE UNIQUE INDEX accounts_wallet_owner_currency_idx
    ON accounts (owner_id, currency) WHERE kind = 'wallet';
CREATE UNIQUE INDEX accounts_system_name_currency_idx 
    ON accounts (name, currency) WHERE kind = 'system';

INSERT INTO accounts(kind, name, currency, normal_balance) VALUES
    ('system', 'settlement', 'EUR', 'debit'),
    ('system', 'settlement', 'GBP', 'debit'),
    ('system', 'settlement', 'JPY', 'debit'),
    ('system', 'settlement', 'USD', 'debit')
ON CONFLICT (name, currency) WHERE kind = 'system' DO NOTHING;

CREATE INDEX entries_account_id_id_idx ON entries (account_id, id);
DROP INDEX entries_account_id_idx;

COMMIT;