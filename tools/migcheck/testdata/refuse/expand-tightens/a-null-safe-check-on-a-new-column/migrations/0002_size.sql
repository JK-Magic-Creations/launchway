ALTER TABLE probe.things ADD COLUMN size integer;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size >= 0 AND size <= 100) NOT VALID;
