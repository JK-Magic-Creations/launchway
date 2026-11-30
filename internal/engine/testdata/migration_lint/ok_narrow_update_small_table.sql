-- compat: additive
-- existing: items
-- class: items small
-- want:
UPDATE items SET note = 'a' WHERE id = 'x';
DELETE FROM items WHERE id = 'y';
