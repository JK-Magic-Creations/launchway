-- compat: additive
-- existing: items
-- class: items small
-- want: additive-breaks-old-code
ALTER TABLE items ALTER COLUMN size TYPE INTEGER;
