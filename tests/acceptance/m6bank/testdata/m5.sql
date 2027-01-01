PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    fingerprint TEXT NOT NULL
, category_changes INTEGER NOT NULL DEFAULT 0) STRICT;
INSERT INTO settings VALUES(1,'b50516b33d0f30643fc6623d0df368dd77603f9b64f87093bf6d2ba784a0b490',1);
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
INSERT INTO accounts VALUES('bank','Example Bank','','bank','JPY',NULL,NULL,NULL,0);
INSERT INTO accounts VALUES('second','Second Bank','','bank','JPY',NULL,NULL,NULL,0);
INSERT INTO accounts VALUES('card','Example Card','','card','JPY',NULL,NULL,NULL,0);
CREATE TABLE account_refs (
    plugin_id  TEXT NOT NULL,
    ref        TEXT NOT NULL,
    account_id TEXT NOT NULL REFERENCES accounts (id),
    used       INTEGER NOT NULL DEFAULT 0 CHECK (used IN (0, 1)),
    PRIMARY KEY (plugin_id, ref)
) STRICT;
INSERT INTO account_refs VALUES('smbc_card','vpass','card',1);
INSERT INTO account_refs VALUES('mf_me','Example Bank','bank',1);
INSERT INTO account_refs VALUES('sony_bank','ordinary','bank',0);
INSERT INTO account_refs VALUES('other','second','second',0);
INSERT INTO account_refs VALUES('other','bank','bank',0);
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
, skipped INTEGER NOT NULL DEFAULT 0, statement_month TEXT, statement_final INTEGER CHECK (statement_final IN (0, 1))) STRICT;
INSERT INTO import_batches VALUES(1,'mf_me','mf_cf_2026-10.csv','28c05cdebecae8d7495b60778015bd9d06a9046b2851493d1395b667d859a92a','99a597be84111aa696dda0ded3dabaa2971bee683ce10d4006c1d7542919dc90','2026-12-01T03:00:00Z','2026-10',NULL,NULL,'2026-12-31T11:23:09Z',1,0,0,0,NULL,NULL);
INSERT INTO import_batches VALUES(2,'mf_me','mf_cf_2026-11.csv','cc3f901e7f1ff15f289b1ed0fc2b2aa15c57a7dc25dd7d2bbb72f5687b4b8582','5deaed0f8982080ddb5ffd5f7ae8eda85bd449f45db90e8dd28cccc531cebf1c','2026-12-01T03:00:00Z','2026-11',NULL,NULL,'2026-12-31T11:23:09Z',1,0,0,0,NULL,NULL);
INSERT INTO import_batches VALUES(3,'smbc_card','202612.csv','e8ec3d81c443c9bdfd20a5b00e0f252800e01288c24a0c43c677f0adbe41e8c8','348ba8ebd6714bd83b1f8662887eb2896e2d85caba8f443eda8fed66493036df','2026-12-01T03:00:00Z',NULL,NULL,NULL,'2026-12-31T11:23:09Z',1,0,0,0,'2026-12',0);
CREATE TABLE batch_accounts (
    batch_id   INTEGER NOT NULL REFERENCES import_batches (id),
    account_id TEXT NOT NULL REFERENCES accounts (id),
    first_date TEXT NOT NULL,
    last_date  TEXT NOT NULL,
    PRIMARY KEY (batch_id, account_id)
) STRICT;
INSERT INTO batch_accounts VALUES(1,'bank','2026-10-20','2026-10-20');
INSERT INTO batch_accounts VALUES(2,'bank','2026-11-20','2026-11-20');
INSERT INTO batch_accounts VALUES(3,'card','2026-11-26','2026-11-26');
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
    ELSE category_by IN ('source', 'rule', 'history') AND category IS NOT NULL END), shop TEXT, statement_month TEXT,
    UNIQUE (import_batch_id, source_line)
) STRICT;
INSERT INTO transactions VALUES(1,'bank','2026-10-20',-200,'JPY',-200,'CAFE','','食費/カフェ',0,1,0,1,'2026-10','2026-10','mf_me','10/20CAFE','5df3e2681bd163a15a8cd7086254435d9dfc85fd2d0deba0362714183467a5ab',1,2,'食費/外食','source','CAFE',NULL);
INSERT INTO transactions VALUES(2,'bank','2026-11-20',-400,'JPY',-400,'CAFE','','食費/カフェ',0,1,0,1,'2026-11','2026-11','mf_me','11/20CAFE','c78fa868ff2ba60966131cc3f96d47a6de3f2b586e0b024e3a47b322ddf015ae',2,2,'日用品','user','CAFE',NULL);
INSERT INTO transactions VALUES(3,'card','2026-11-26',-333,'JPY',-333,'BOOKS','ご本人','',0,1,NULL,NULL,'2026-11',NULL,'smbc_card',NULL,'4ca67b2bef4b2c5dfdadb9862429e35a73fdb763c0bd8479327e0552f4614a1f',3,1,NULL,NULL,'BOOKS','2026-12');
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
INSERT INTO cutover VALUES(1,'2026-11',25,'previous_business_day','2026-11-25','cc3f901e7f1ff15f289b1ed0fc2b2aa15c57a7dc25dd7d2bbb72f5687b4b8582','2026-12-31T11:23:09Z',1);
CREATE TABLE learned_categories (
    account_id TEXT NOT NULL REFERENCES accounts (id),
    shop       TEXT NOT NULL CHECK (shop <> ''),
    category   TEXT NOT NULL,
    PRIMARY KEY (account_id, shop)
) STRICT;
INSERT INTO learned_categories VALUES('bank','CAFE','日用品');
CREATE TABLE final_statements (
    plugin_id       TEXT NOT NULL,
    statement_month TEXT NOT NULL,
    file_sha256     TEXT NOT NULL,
    PRIMARY KEY (plugin_id, statement_month)
) STRICT;
CREATE TABLE final_rows (
    plugin_id       TEXT NOT NULL,
    statement_month TEXT NOT NULL,
    identity_key    TEXT NOT NULL,
    n               INTEGER NOT NULL CHECK (n > 0),
    PRIMARY KEY (plugin_id, statement_month, identity_key),
    FOREIGN KEY (plugin_id, statement_month) REFERENCES final_statements (plugin_id, statement_month)
) STRICT;
CREATE TABLE web_sessions (
    session_sha256 TEXT PRIMARY KEY,
    key_sha256     TEXT NOT NULL, -- of the owner's key that it was made with
    ends_at        TEXT NOT NULL  -- UTC
) STRICT;
CREATE TABLE checked_rows (
    transaction_id INTEGER PRIMARY KEY REFERENCES transactions (id),
    checked_at     TEXT NOT NULL -- UTC
) STRICT;
INSERT INTO checked_rows VALUES(3,'2026-12-31T11:23:09Z');
PRAGMA writable_schema=ON;
CREATE TABLE IF NOT EXISTS sqlite_sequence(name,seq);
DELETE FROM sqlite_sequence;
INSERT INTO sqlite_sequence VALUES('import_batches',3);
INSERT INTO sqlite_sequence VALUES('transactions',3);
CREATE INDEX import_batches_file ON import_batches (file_key);
CREATE INDEX import_batches_bytes ON import_batches (file_sha256);
CREATE UNIQUE INDEX transactions_external_id ON transactions (plugin_id, external_id)
    WHERE external_id IS NOT NULL;
CREATE INDEX transactions_identity ON transactions (identity_key);
CREATE INDEX transactions_date ON transactions (date);
CREATE INDEX transactions_account ON transactions (account_id);
CREATE INDEX transactions_shop ON transactions (account_id, shop);
CREATE INDEX transactions_statement ON transactions (plugin_id, statement_month);
CREATE INDEX transactions_period ON transactions (period, date);
PRAGMA writable_schema=OFF;
COMMIT;
PRAGMA user_version = 5;
