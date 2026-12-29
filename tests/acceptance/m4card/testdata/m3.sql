PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    fingerprint TEXT NOT NULL
) STRICT;
INSERT INTO settings VALUES(1,'2afceee10350b543766885769a4c14258cf5ae2932961a9b7161977544662444');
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
INSERT INTO accounts VALUES('card','Example Card','','card','JPY',NULL,NULL,NULL,0);
CREATE TABLE account_refs (
    plugin_id  TEXT NOT NULL,
    ref        TEXT NOT NULL,
    account_id TEXT NOT NULL REFERENCES accounts (id),
    used       INTEGER NOT NULL DEFAULT 0 CHECK (used IN (0, 1)),
    PRIMARY KEY (plugin_id, ref)
) STRICT;
INSERT INTO account_refs VALUES('smbc_card','vpass','card',0);
INSERT INTO account_refs VALUES('mf_me','Example Card','card',1);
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
, skipped INTEGER NOT NULL DEFAULT 0) STRICT;
INSERT INTO import_batches VALUES(1,'mf_me','mf_cf_2026-10.csv','7ba1f63ad05d6c8d5827080683d851756a6bd0744a7cfd5b79ace7bac3a0c227','188c161f30b797093ee227a2121e5298ad728a34a5c5f17838fea7146520b3be','2026-12-01T03:00:00Z','2026-10',NULL,NULL,'2026-12-28T12:01:26Z',1,0,0,0);
INSERT INTO import_batches VALUES(2,'mf_me','mf_cf_2026-11.csv','1be9bfa874732ecc53b7a5f1d168ba71b154838ac97ac5f15c7ea924df0f8bfc','9e341e4a1430e5bd6d63ea211be8b09137a16cb6444e8abfce8fa0cab647f8c5','2026-12-01T03:00:00Z','2026-11',NULL,NULL,'2026-12-28T12:01:26Z',3,0,0,0);
CREATE TABLE batch_accounts (
    batch_id   INTEGER NOT NULL REFERENCES import_batches (id),
    account_id TEXT NOT NULL REFERENCES accounts (id),
    first_date TEXT NOT NULL,
    last_date  TEXT NOT NULL,
    PRIMARY KEY (batch_id, account_id)
) STRICT;
INSERT INTO batch_accounts VALUES(1,'card','2026-10-10','2026-10-10');
INSERT INTO batch_accounts VALUES(2,'card','2026-11-20','2026-11-24');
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
    source_line        INTEGER NOT NULL, category TEXT, category_by TEXT CHECK (CASE
    WHEN category_by IS NULL THEN category IS NULL
    WHEN category_by = 'user' THEN 1 -- also without a category: the user wants none
    ELSE category_by IN ('source', 'rule', 'history') AND category IS NOT NULL END), shop TEXT,
    UNIQUE (import_batch_id, source_line)
) STRICT;
INSERT INTO transactions VALUES(1,'card','2026-10-10',-400,'JPY',-400,'CAFE','','食費/カフェ',0,1,0,1,'2026-10','2026-10','mf_me','10-10CAFE','5c8c47d81852214944a6b2094cd4b705257b7982b8f8d39dd889a8c027a149cc',1,2,'食費/外食','source','CAFE');
INSERT INTO transactions VALUES(2,'card','2026-11-20',-450,'JPY',-450,'CAFE','','食費/カフェ',0,1,0,1,'2026-11','2026-11','mf_me','11-20CAFE','02b637ec5f46be98497e1e8e86653115e12014614404b6920e76893670dc2d1e',2,2,'学び','user','CAFE');
INSERT INTO transactions VALUES(3,'card','2026-11-22',-300,'JPY',-300,'LATE','','食費/カフェ',0,1,0,1,'2026-11','2026-11','mf_me','11-22LATE','6de768767f44ac69c2d1ad12bd42f795cbe64a946821495f9ee4e3ebe3ef139a',2,3,'食費/外食','source','LATE');
INSERT INTO transactions VALUES(4,'card','2026-11-24',-600,'JPY',-600,'LAST','','食費/カフェ',0,1,0,1,'2026-11','2026-11','mf_me','11-24LAST','bd196655d20aca3cfea842198fbcaf3772899031ae067a3f86dafaa8e3699329',2,4,'食費/外食','source','LAST');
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
CREATE TABLE asset_class_snapshots (
    date            TEXT NOT NULL,
    asset_class     TEXT NOT NULL,
    amount_jpy      INTEGER NOT NULL,
    import_batch_id INTEGER NOT NULL REFERENCES import_batches (id),
    source_line     INTEGER NOT NULL,
    PRIMARY KEY (date, asset_class)
) STRICT;
CREATE TABLE cutover (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    label        TEXT NOT NULL,    -- the last ME period that is used
    start_day    INTEGER NOT NULL, -- the ME period rule
    shift        TEXT NOT NULL,
    date         TEXT NOT NULL,    -- the first day of the new sources
    file_sha256  TEXT NOT NULL,    -- the ME file of the last period
    confirmed_at TEXT NOT NULL,
    used         INTEGER NOT NULL DEFAULT 0 CHECK (used IN (0, 1)) -- 1 = locked
) STRICT;
INSERT INTO cutover VALUES(1,'2026-11',25,'previous_business_day','2026-11-25','1be9bfa874732ecc53b7a5f1d168ba71b154838ac97ac5f15c7ea924df0f8bfc','2026-12-28T12:01:26Z',1);
CREATE TABLE learned_categories (
    account_id TEXT NOT NULL REFERENCES accounts (id),
    shop       TEXT NOT NULL CHECK (shop <> ''),
    category   TEXT NOT NULL,
    PRIMARY KEY (account_id, shop)
) STRICT;
INSERT INTO learned_categories VALUES('card','CAFE','学び');
PRAGMA writable_schema=ON;
CREATE TABLE IF NOT EXISTS sqlite_sequence(name,seq);
DELETE FROM sqlite_sequence;
INSERT INTO sqlite_sequence VALUES('import_batches',2);
INSERT INTO sqlite_sequence VALUES('transactions',4);
CREATE INDEX import_batches_file ON import_batches (file_key);
CREATE INDEX import_batches_bytes ON import_batches (file_sha256);
CREATE UNIQUE INDEX transactions_external_id ON transactions (plugin_id, external_id)
    WHERE external_id IS NOT NULL;
CREATE INDEX transactions_identity ON transactions (identity_key);
CREATE INDEX transactions_date ON transactions (date);
CREATE INDEX transactions_account ON transactions (account_id);
CREATE INDEX transactions_shop ON transactions (account_id, shop);
PRAGMA writable_schema=OFF;
COMMIT;
PRAGMA user_version = 3;
