ALTER TABLE probe.things ADD COLUMN size integer;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size IS NOT NULL) NOT VALID;
