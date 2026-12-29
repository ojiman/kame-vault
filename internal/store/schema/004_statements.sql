-- Card files are for one payment month, before or after its charges are final (design 6.4).
ALTER TABLE import_batches ADD COLUMN statement_month TEXT; -- NULL = not a card file
ALTER TABLE import_batches ADD COLUMN statement_final INTEGER CHECK (statement_final IN (0, 1));
ALTER TABLE transactions ADD COLUMN statement_month TEXT;
CREATE INDEX transactions_statement ON transactions (plugin_id, statement_month);

-- The final list of a payment month, and the file that it was made from.
CREATE TABLE final_statements (
    plugin_id       TEXT NOT NULL,
    statement_month TEXT NOT NULL,
    file_sha256     TEXT NOT NULL,
    PRIMARY KEY (plugin_id, statement_month)
) STRICT;

-- How often each row is in that list. Rows that the cutover skipped are not here.
CREATE TABLE final_rows (
    plugin_id       TEXT NOT NULL,
    statement_month TEXT NOT NULL,
    identity_key    TEXT NOT NULL,
    n               INTEGER NOT NULL CHECK (n > 0),
    PRIMARY KEY (plugin_id, statement_month, identity_key),
    FOREIGN KEY (plugin_id, statement_month) REFERENCES final_statements (plugin_id, statement_month)
) STRICT;
