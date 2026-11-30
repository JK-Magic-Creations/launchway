-- compat: additive
-- existing: items
-- class: items small
-- want:
ALTER TABLE items ADD COLUMN serial INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN blob TEXT NOT NULL DEFAULT '';
