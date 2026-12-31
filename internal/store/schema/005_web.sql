-- The page (design 10): who is logged in, and what the user has checked (design 6.9).
CREATE TABLE web_sessions (
    session_sha256 TEXT PRIMARY KEY,
    key_sha256     TEXT NOT NULL, -- of the owner's key that it was made with
    ends_at        TEXT NOT NULL  -- UTC
) STRICT;
CREATE TABLE checked_rows (
    transaction_id INTEGER PRIMARY KEY REFERENCES transactions (id),
    checked_at     TEXT NOT NULL -- UTC
) STRICT;
-- Goes up each time the user sets a category (design 10.2).
ALTER TABLE settings ADD COLUMN category_changes INTEGER NOT NULL DEFAULT 0;
CREATE INDEX transactions_period ON transactions (period, date);
