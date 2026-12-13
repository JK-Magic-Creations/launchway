ALTER TABLE probe.things ADD COLUMN size integer DEFAULT 1;

ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size > 0 AND size IS NOT NULL) NOT VALID;
