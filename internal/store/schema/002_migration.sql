-- What the user confirmed with kv migrate confirm (design 6.7). It counts as long
-- as kv.json and the ME file of that period stay the same.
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

ALTER TABLE import_batches ADD COLUMN skipped INTEGER NOT NULL DEFAULT 0; -- by the cutover
