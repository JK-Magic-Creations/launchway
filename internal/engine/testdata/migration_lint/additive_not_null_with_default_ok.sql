-- compat: additive
-- existing: items
-- class: items small
-- want:
ALTER TABLE items ADD COLUMN owner TEXT NOT NULL DEFAULT '';
