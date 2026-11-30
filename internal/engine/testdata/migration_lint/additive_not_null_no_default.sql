-- compat: additive
-- existing: items
-- class: items small
-- want: additive-breaks-old-code
ALTER TABLE items ADD COLUMN owner TEXT NOT NULL;
