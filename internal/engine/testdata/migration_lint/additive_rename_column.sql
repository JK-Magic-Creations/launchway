-- compat: additive
-- existing: items
-- class: items small
-- want: additive-breaks-old-code
ALTER TABLE items RENAME COLUMN note TO remark;
