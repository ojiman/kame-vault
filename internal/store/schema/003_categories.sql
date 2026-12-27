-- Where the category of a row comes from is in design 6.8. The tree is only in kv.json.
ALTER TABLE transactions ADD COLUMN category TEXT; -- full name; NULL = uncategorized
ALTER TABLE transactions ADD COLUMN category_by TEXT CHECK (CASE
    WHEN category_by IS NULL THEN category IS NULL
    WHEN category_by = 'user' THEN 1 -- also without a category: the user wants none
    ELSE category_by IN ('source', 'rule', 'history') AND category IS NOT NULL END);
-- The description without what does not matter in it. Rows of one account with the
-- same one are from one shop. NULL only until kv has filled it in for older rows.
ALTER TABLE transactions ADD COLUMN shop TEXT;
CREATE INDEX transactions_shop ON transactions (account_id, shop);

-- What the user chose last for a shop.
CREATE TABLE learned_categories (
    account_id TEXT NOT NULL REFERENCES accounts (id),
    shop       TEXT NOT NULL CHECK (shop <> ''),
    category   TEXT NOT NULL,
    PRIMARY KEY (account_id, shop)
) STRICT;
