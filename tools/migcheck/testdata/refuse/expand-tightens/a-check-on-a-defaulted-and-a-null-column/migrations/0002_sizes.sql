ALTER TABLE probe.things ADD COLUMN low integer;

ALTER TABLE probe.things ADD COLUMN high integer DEFAULT 0;

ALTER TABLE probe.things ADD CONSTRAINT things_sizes_check CHECK (low > 0 AND high > 5) NOT VALID;
