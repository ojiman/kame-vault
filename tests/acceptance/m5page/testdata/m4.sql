PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    fingerprint TEXT NOT NULL
) STRICT;
INSERT INTO settings VALUES(1,'51ec8bd57ef6daa0c7a6b816b4853501bb9dbad1066c098a31ab15eb74f57618');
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
INSERT INTO account_refs VALUES('smbc_card','vpass','card',1);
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
, skipped INTEGER NOT NULL DEFAULT 0, statement_month TEXT, statement_final INTEGER CHECK (statement_final IN (0, 1))) STRICT;
INSERT INTO import_batches VALUES(1,'mf_me','mf_cf_2026-11.csv','e860f09823dc5ba9dee69929e76ac181c177a494cb186bf3bd6af18214a15544','f87b7664d5cbc3f19f29d361a2cca059732e965ab2cecfa3fbb47fcfed795c4d','2026-12-01T03:00:00Z','2026-11',NULL,NULL,'2026-12-30T14:53:29Z',3,0,0,0,NULL,NULL);
INSERT INTO import_batches VALUES(2,'smbc_card','202701.csv','f950a781fa548e235644257c40f854ac39901bfae5b30d48de88909055aac285','48d0b0a7de8e234b606e07bcc60a92a7d0734ee302376ceee9079ccb00edb2b6','2026-12-01T03:00:00Z',NULL,NULL,NULL,'2026-12-30T14:53:29Z',3,0,0,0,'2027-01',0);
INSERT INTO import_batches VALUES(3,'smbc_card','202701.csv','5701f865e329a06dca277ce7ec5bbeaca69883152f606a3d91202533b703505e','694ed8020de421a6cfcee598ceff27bec4227c601c129003b52e6d564e0438b8','2026-12-01T03:00:00Z',NULL,NULL,NULL,'2026-12-30T14:53:29Z',0,2,0,0,'2027-01',1);
CREATE TABLE batch_accounts (
    batch_id   INTEGER NOT NULL REFERENCES import_batches (id),
    account_id TEXT NOT NULL REFERENCES accounts (id),
    first_date TEXT NOT NULL,
    last_date  TEXT NOT NULL,
    PRIMARY KEY (batch_id, account_id)
) STRICT;
INSERT INTO batch_accounts VALUES(1,'card','2026-11-10','2026-11-24');
INSERT INTO batch_accounts VALUES(2,'card','2026-12-01','2026-12-05');
INSERT INTO batch_accounts VALUES(3,'card','2026-12-04','2026-12-05');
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
INSERT INTO transactions VALUES(1,'card','2026-11-24',-500,'JPY',-500,'CAFE','','食費/カフェ',0,1,0,1,'2026-11','2026-11','mf_me','a1','4a86f61428febad84fbdef5782f7b0cd01d4c2d831d9a0f43d25c0f09cdf25cc',1,2,'食費/外食','source','CAFE',NULL);
INSERT INTO transactions VALUES(2,'card','2026-11-20',-800,'JPY',-800,'LEFT OUT','','その他/その他',0,0,0,0,'2026-11','2026-11','mf_me','a2','1f5aeab1d64798421689ef8423a23b26b0f8d79918634d5514e8a51d78616eac',1,3,NULL,NULL,'LEFTOUT',NULL);
INSERT INTO transactions VALUES(3,'card','2026-11-10',-450,'JPY',-450,'CAFE','','食費/カフェ',0,1,0,1,'2026-11','2026-11','mf_me','a3','ba2da96737bc57288f3627afa32b8b287350b81ea8977b38466ec0eaf61ad52f',1,4,'食費/外食','source','CAFE',NULL);
INSERT INTO transactions VALUES(4,'card','2026-12-05',-1234,'JPY',-1234,'EXAMPLE STORE','ご本人','',0,1,NULL,NULL,'2026-12',NULL,'smbc_card',NULL,'b9f8ca2789eefa994cd9a94c29d8f53ebe6875906ba96f6ea4f1ea0ea9969ce7',2,1,'学び','user','EXAMPLESTORE','2027-01');
INSERT INTO transactions VALUES(5,'card','2026-12-04',-600,'JPY',-600,'CAFE','ご本人','',0,1,NULL,NULL,'2026-12',NULL,'smbc_card',NULL,'549d757345aa7cb1fb3c8c6de32d1eb1e9a64393699e7044195bf984f636fcfb',2,2,'食費/外食','history','CAFE','2027-01');
INSERT INTO transactions VALUES(6,'card','2026-12-01',-700,'JPY',-700,'MOVED','ご本人','',0,1,NULL,NULL,'2026-12',NULL,'smbc_card',NULL,'e17b7cd8ba51da85212f482ab9b4816eb33603f705cfcf1bce887d77a92df444',2,3,NULL,NULL,'MOVED','2027-01');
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
INSERT INTO matched_rows VALUES(3,2,'card','2026-12-05',-1234,'JPY','EXAMPLE STORE','EXAMPLE TARO','',NULL,NULL,NULL,'b9f8ca2789eefa994cd9a94c29d8f53ebe6875906ba96f6ea4f1ea0ea9969ce7',NULL);
INSERT INTO matched_rows VALUES(3,3,'card','2026-12-04',-600,'JPY','CAFE','EXAMPLE TARO','',NULL,NULL,NULL,'549d757345aa7cb1fb3c8c6de32d1eb1e9a64393699e7044195bf984f636fcfb',NULL);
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
INSERT INTO cutover VALUES(1,'2026-11',25,'previous_business_day','2026-11-25','e860f09823dc5ba9dee69929e76ac181c177a494cb186bf3bd6af18214a15544','2026-12-30T14:53:29Z',1);
CREATE TABLE learned_categories (
    account_id TEXT NOT NULL REFERENCES accounts (id),
    shop       TEXT NOT NULL CHECK (shop <> ''),
    category   TEXT NOT NULL,
    PRIMARY KEY (account_id, shop)
) STRICT;
INSERT INTO learned_categories VALUES('card','EXAMPLESTORE','学び');
CREATE TABLE final_statements (
    plugin_id       TEXT NOT NULL,
    statement_month TEXT NOT NULL,
    file_sha256     TEXT NOT NULL,
    PRIMARY KEY (plugin_id, statement_month)
) STRICT;
INSERT INTO final_statements VALUES('smbc_card','2027-01','5701f865e329a06dca277ce7ec5bbeaca69883152f606a3d91202533b703505e');
CREATE TABLE final_rows (
    plugin_id       TEXT NOT NULL,
    statement_month TEXT NOT NULL,
    identity_key    TEXT NOT NULL,
    n               INTEGER NOT NULL CHECK (n > 0),
    PRIMARY KEY (plugin_id, statement_month, identity_key),
    FOREIGN KEY (plugin_id, statement_month) REFERENCES final_statements (plugin_id, statement_month)
) STRICT;
INSERT INTO final_rows VALUES('smbc_card','2027-01','b9f8ca2789eefa994cd9a94c29d8f53ebe6875906ba96f6ea4f1ea0ea9969ce7',1);
INSERT INTO final_rows VALUES('smbc_card','2027-01','549d757345aa7cb1fb3c8c6de32d1eb1e9a64393699e7044195bf984f636fcfb',1);
PRAGMA writable_schema=ON;
CREATE TABLE IF NOT EXISTS sqlite_sequence(name,seq);
DELETE FROM sqlite_sequence;
INSERT INTO sqlite_sequence VALUES('import_batches',3);
INSERT INTO sqlite_sequence VALUES('transactions',6);
CREATE INDEX import_batches_file ON import_batches (file_key);
CREATE INDEX import_batches_bytes ON import_batches (file_sha256);
CREATE UNIQUE INDEX transactions_external_id ON transactions (plugin_id, external_id)
    WHERE external_id IS NOT NULL;
CREATE INDEX transactions_identity ON transactions (identity_key);
CREATE INDEX transactions_date ON transactions (date);
CREATE INDEX transactions_account ON transactions (account_id);
CREATE INDEX transactions_shop ON transactions (account_id, shop);
CREATE INDEX transactions_statement ON transactions (plugin_id, statement_month);
PRAGMA writable_schema=OFF;
COMMIT;
PRAGMA user_version = 4;
