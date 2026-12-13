ALTER TABLE probe.things ADD COLUMN size integer CONSTRAINT things_size_check CHECK (size IS NOT NULL);
