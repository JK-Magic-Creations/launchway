-- compat: breaking
-- existing: items
-- class: items small
-- want:
CREATE TABLE items_new (id TEXT PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO items_new(id, name) SELECT id, name FROM items;
DROP TABLE items;
ALTER TABLE items_new RENAME TO items;
CREATE INDEX items_name ON items(name);
