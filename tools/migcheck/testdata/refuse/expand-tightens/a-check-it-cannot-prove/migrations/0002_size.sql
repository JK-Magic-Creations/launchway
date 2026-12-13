ALTER TABLE probe.things ADD COLUMN size integer DEFAULT 0;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (abs(size) < 10) NOT VALID;
