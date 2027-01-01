-- What a bank account had at the end of a day (design 6.6): the one of the file with the
-- most rows on that day.
CREATE TABLE balance_snapshots (
    account_id      TEXT NOT NULL REFERENCES accounts (id),
    date            TEXT NOT NULL,
    amount          INTEGER NOT NULL,
    currency        TEXT NOT NULL,
    day_rows        INTEGER NOT NULL CHECK (day_rows > 0), -- of the account on that day in the file
    disputed        INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)), -- another file with as many rows has another balance
    import_batch_id INTEGER NOT NULL REFERENCES import_batches (id),
    source_line     INTEGER NOT NULL,
    PRIMARY KEY (account_id, date)
) STRICT;

-- Transfers, as the user showed kv (design 6.8). Only rows of bank files can be marked.
CREATE TABLE bank_batches (
    batch_id INTEGER PRIMARY KEY REFERENCES import_batches (id)
) STRICT;
CREATE TABLE learned_transfers (
    account_id TEXT NOT NULL REFERENCES accounts (id),
    shop       TEXT NOT NULL CHECK (shop <> ''),
    PRIMARY KEY (account_id, shop)
) STRICT;
-- Who decided transactions.is_transfer: 'rule' = marked from learned_transfers, 'user' = the
-- user, for this row alone. All other rows are as the file says.
CREATE TABLE transfer_marks (
    transaction_id INTEGER PRIMARY KEY REFERENCES transactions (id),
    set_by         TEXT NOT NULL CHECK (set_by IN ('rule', 'user'))
) STRICT;

-- The check of the rows looks at each day of an account.
DROP INDEX transactions_account;
CREATE INDEX transactions_account ON transactions (account_id, date);
