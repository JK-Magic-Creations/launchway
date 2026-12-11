ALTER TABLE probe.things ADD CONSTRAINT things_size_check CHECK (size >= 0) NOT VALID;
