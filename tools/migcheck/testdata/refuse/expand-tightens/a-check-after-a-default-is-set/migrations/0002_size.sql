ALTER TABLE probe.things ADD COLUMN size integer;

ALTER TABLE probe.things ALTER COLUMN size SET DEFAULT 0;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size > 0) NOT VALID;
