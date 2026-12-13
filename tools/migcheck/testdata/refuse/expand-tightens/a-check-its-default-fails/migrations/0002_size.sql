ALTER TABLE probe.things ADD COLUMN size integer DEFAULT 0;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size > 0) NOT VALID;
