ALTER TABLE probe.things ADD CONSTRAINT things_kind_check CHECK (kind IN ('a', 'b', 'c')) NOT VALID;
