ALTER TABLE probe.things DROP CONSTRAINT things_kind_check;
ALTER TABLE probe.things ADD CONSTRAINT things_kind_check CHECK (kind IN ('a', 'b', 'c') AND other <> '') NOT VALID;
