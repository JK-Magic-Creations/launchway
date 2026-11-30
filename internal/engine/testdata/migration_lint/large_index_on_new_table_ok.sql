-- compat: additive
-- existing:
-- class: logs grows
-- want:
CREATE TABLE logs (id {{ID}}, at {{BIG}} NOT NULL);
CREATE INDEX logs_at ON logs(at);
