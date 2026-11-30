-- compat: additive
-- existing: items
-- class: items small
-- want:
ALTER TABLE items ADD COLUMN concurrently_done INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN md5 TEXT NOT NULL DEFAULT 'md5 concurrently PRAGMA';
UPDATE items SET note = 'ILIKE :: BYTEA' WHERE id = 'x';
