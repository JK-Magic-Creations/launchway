-- compat: additive
-- kind: online
-- class: fresh grows
-- step: owner | build | CREATE INDEX fresh_at ON fresh(at)
-- want: large-index-not-concurrent
CREATE TABLE fresh (id TEXT PRIMARY KEY, at INTEGER NOT NULL);
