-- Money is an integer in the minor unit of its currency (yen, cents).
-- Dates are YYYY-MM-DD. Booleans are 0 or 1.

-- Which kv.json was taken over last. A kv that still runs with another one stores
-- nothing more.
CREATE TABLE settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    fingerprint TEXT NOT NULL
) STRICT;

-- A copy of the accounts in kv.json. The user changes them there.
CREATE TABLE accounts (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    institution  TEXT NOT NULL,
    kind         TEXT NOT NULL,
    currency     TEXT NOT NULL,
    tax_wrapper  TEXT,
    opened_at    TEXT,
    closed_at    TEXT,
    is_liability INTEGER NOT NULL CHECK (is_liability IN (0, 1))
) STRICT;

-- A copy of the account refs in kv.json. A ref that an import has used can never
-- mean another account: the same rows would come in again.
CREATE TABLE account_refs (
    plugin_id  TEXT NOT NULL,
    ref        TEXT NOT NULL,
    account_id TEXT NOT NULL REFERENCES accounts (id),
    used       INTEGER NOT NULL DEFAULT 0 CHECK (used IN (0, 1)),
    PRIMARY KEY (plugin_id, ref)
) STRICT;

-- One row per imported file, and one more each time it is read again.
CREATE TABLE import_batches (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    plugin_id      TEXT NOT NULL,
    file_name      TEXT NOT NULL,
    file_sha256    TEXT NOT NULL,
    file_key       TEXT NOT NULL, -- equal for "the same file" (design 6.4)
    file_time      TEXT NOT NULL, -- when the file was last changed, UTC
    source_period  TEXT,
    coverage_from  TEXT,
    coverage_to    TEXT,
    imported_at    TEXT NOT NULL,
    inserted       INTEGER NOT NULL,
    already_stored INTEGER NOT NULL,
    different      INTEGER NOT NULL
) STRICT;
CREATE INDEX import_batches_file ON import_batches (file_key);
CREATE INDEX import_batches_bytes ON import_batches (file_sha256);

-- The first and last row of each account in each file, also rows that were not added.
CREATE TABLE batch_accounts (
    batch_id   INTEGER NOT NULL REFERENCES import_batches (id),
    account_id TEXT NOT NULL REFERENCES accounts (id),
    first_date TEXT NOT NULL,
    last_date  TEXT NOT NULL,
    PRIMARY KEY (batch_id, account_id)
) STRICT;

CREATE TABLE transactions (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id         TEXT NOT NULL REFERENCES accounts (id),
    date               TEXT NOT NULL,
    amount             INTEGER NOT NULL, -- negative = money out
    currency           TEXT NOT NULL,
    amount_jpy         INTEGER,          -- NULL = no exchange rate
    description        TEXT NOT NULL,
    memo               TEXT NOT NULL,
    source_category    TEXT NOT NULL,
    is_transfer        INTEGER NOT NULL CHECK (is_transfer IN (0, 1)),
    include_in_totals  INTEGER NOT NULL CHECK (include_in_totals IN (0, 1)),
    source_is_transfer INTEGER CHECK (source_is_transfer IN (0, 1)), -- NULL = the file does not say
    source_in_totals   INTEGER CHECK (source_in_totals IN (0, 1)),
    period             TEXT NOT NULL,
    source_period      TEXT,
    plugin_id          TEXT NOT NULL,
    external_id        TEXT, -- NULL = the file has no ID
    identity_key       TEXT NOT NULL,
    import_batch_id    INTEGER NOT NULL REFERENCES import_batches (id),
    source_line        INTEGER NOT NULL,
    UNIQUE (import_batch_id, source_line)
) STRICT;
CREATE UNIQUE INDEX transactions_external_id ON transactions (plugin_id, external_id)
    WHERE external_id IS NOT NULL;
CREATE INDEX transactions_identity ON transactions (identity_key);
CREATE INDEX transactions_date ON transactions (date);
CREATE INDEX transactions_account ON transactions (account_id);

-- Rows that were not added, because an equal row is stored.
CREATE TABLE matched_rows (
    batch_id             INTEGER NOT NULL REFERENCES import_batches (id),
    line                 INTEGER NOT NULL,
    account_id           TEXT NOT NULL REFERENCES accounts (id),
    date                 TEXT NOT NULL,
    amount               INTEGER NOT NULL,
    currency             TEXT NOT NULL,
    description          TEXT NOT NULL,
    memo                 TEXT NOT NULL,
    source_category      TEXT NOT NULL,
    source_is_transfer   INTEGER CHECK (source_is_transfer IN (0, 1)),
    source_in_totals     INTEGER CHECK (source_in_totals IN (0, 1)),
    source_period        TEXT,
    identity_key         TEXT NOT NULL,
    added_at             TEXT, -- NULL = the user has not added it
    PRIMARY KEY (batch_id, line)
) STRICT;

-- Totals by asset class from the migration. They belong to no account.
CREATE TABLE asset_class_snapshots (
    date            TEXT NOT NULL,
    asset_class     TEXT NOT NULL,
    amount_jpy      INTEGER NOT NULL,
    import_batch_id INTEGER NOT NULL REFERENCES import_batches (id),
    source_line     INTEGER NOT NULL,
    PRIMARY KEY (date, asset_class)
) STRICT;
