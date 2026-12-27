PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    fingerprint TEXT NOT NULL
) STRICT;
INSERT INTO settings VALUES(1,'2b8ec7c975107545370dfb7817b64a15349858fb03ae74f3de49b34b7decdef8');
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
INSERT INTO accounts VALUES('card_a','Example card_a','','card','JPY',NULL,NULL,NULL,0);
INSERT INTO accounts VALUES('card_b','Example card_b','','card','JPY',NULL,NULL,NULL,0);
INSERT INTO accounts VALUES('bank','Example bank','','bank','JPY',NULL,NULL,NULL,0);
CREATE TABLE account_refs (
    plugin_id  TEXT NOT NULL,
    ref        TEXT NOT NULL,
    account_id TEXT NOT NULL REFERENCES accounts (id),
    used       INTEGER NOT NULL DEFAULT 0 CHECK (used IN (0, 1)),
    PRIMARY KEY (plugin_id, ref)
) STRICT;
INSERT INTO account_refs VALUES('mf_me','Example Card','card_a',1);
INSERT INTO account_refs VALUES('mf_me','Example Bank','bank',0);
INSERT INTO account_refs VALUES('test_card','CARD-A','card_a',1);
INSERT INTO account_refs VALUES('test_card','CARD-B','card_b',0);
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
INSERT INTO import_batches VALUES(1,'mf_me','mf_cf_2026-10.csv','4b60e0619343e4b1a4035b2db55fb1f49eb3b4dac8ada13f1a2dc78133ceee0f','fc2b758477372bfe4d3ae6fcd49753e9b8281aa7a083d3a1cbc5573d826c918e','2026-12-01T03:00:00Z','2026-10',NULL,NULL,'2026-12-27T06:13:45Z',2,0,0,0);
INSERT INTO import_batches VALUES(2,'test_card','card_1.csv','4e8f9c8a46ca106c0f380a957349f8ae6a25af972af5fad31c0e07c4427e2292','b6fdffbcbefc01228aebc1dac16340de6172b0975494c2cfb723e8092e4a82cb','2026-12-01T03:00:00Z',NULL,NULL,NULL,'2026-12-27T06:13:45Z',3,0,0,0);
CREATE TABLE batch_accounts (
    batch_id   INTEGER NOT NULL REFERENCES import_batches (id),
    account_id TEXT NOT NULL REFERENCES accounts (id),
    first_date TEXT NOT NULL,
    last_date  TEXT NOT NULL,
    PRIMARY KEY (batch_id, account_id)
) STRICT;
INSERT INTO batch_accounts VALUES(1,'card_a','2026-10-05','2026-10-06');
INSERT INTO batch_accounts VALUES(2,'card_a','2026-11-26','2026-11-27');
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
INSERT INTO transactions VALUES(1,'card_a','2026-10-05',-1000,'JPY',-1000,'CAFE','','食費/カフェ',0,1,0,1,'2026-10','2026-10','mf_me','10-05CAFE','19dbb97b3004f6189bdcc0a55be3801f756a29ee373eddd02ca0b10ba6b9c63b',1,2);
INSERT INTO transactions VALUES(2,'card_a','2026-10-06',-1000,'JPY',-1000,'BOOKS','','趣味/本',0,1,0,1,'2026-10','2026-10','mf_me','10-06BOOKS','eca59e6267ba0ae6c6009b3dbf3c8ff08a1b5f2c292ead5eddf2980fda8bfa0a',1,3);
INSERT INTO transactions VALUES(3,'card_a','2026-11-26',-500,'JPY',-500,'CAFE','','',0,1,NULL,NULL,'2026-11',NULL,'test_card',NULL,'9a87cf23ed013613354a72b44545757ab18a14bafe468919c794a7f597f65e2c',2,2);
INSERT INTO transactions VALUES(4,'card_a','2026-11-26',-500,'JPY',-500,'ＳＨＯＰ','','',0,1,NULL,NULL,'2026-11',NULL,'test_card',NULL,'79737f7252bd88f780272ab223ccea21ad3556e4146613f0c055396eba274598',2,3);
INSERT INTO transactions VALUES(5,'card_a','2026-11-27',-500,'JPY',-500,'SHOP','','',0,1,NULL,NULL,'2026-11',NULL,'test_card',NULL,'a7e3c72b0c47a5e446b9bd139adf9d3969ac50fac2021e6ade5f570abd91cd5b',2,4);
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
INSERT INTO cutover VALUES(1,'2026-11',25,'previous_business_day','2026-11-25','c4949bb83c13b002d7d2220d199603d6423402993ed7b354f8fe8f9aa6bca2f7','2026-12-27T06:13:45Z',1);
PRAGMA writable_schema=ON;
CREATE TABLE IF NOT EXISTS sqlite_sequence(name,seq);
DELETE FROM sqlite_sequence;
INSERT INTO sqlite_sequence VALUES('import_batches',2);
INSERT INTO sqlite_sequence VALUES('transactions',5);
CREATE INDEX import_batches_file ON import_batches (file_key);
CREATE INDEX import_batches_bytes ON import_batches (file_sha256);
CREATE UNIQUE INDEX transactions_external_id ON transactions (plugin_id, external_id)
    WHERE external_id IS NOT NULL;
CREATE INDEX transactions_identity ON transactions (identity_key);
CREATE INDEX transactions_date ON transactions (date);
CREATE INDEX transactions_account ON transactions (account_id);
PRAGMA writable_schema=OFF;
COMMIT;
PRAGMA user_version = 2;
