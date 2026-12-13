ALTER TABLE probe.things ADD COLUMN size int4 DEFAULT 1;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size > 0) NOT VALID;

ALTER TABLE probe.things ALTER COLUMN size SET DEFAULT -1;
