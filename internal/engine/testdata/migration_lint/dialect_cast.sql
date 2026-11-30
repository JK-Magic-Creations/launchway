-- compat: additive
-- existing:
-- class: gadgets small
-- want: dialect-raw-sql
CREATE TABLE gadgets (id {{ID}}, at {{BIG}} NOT NULL DEFAULT 0);
UPDATE gadgets SET at = CAST(at AS TEXT)::bigint;
