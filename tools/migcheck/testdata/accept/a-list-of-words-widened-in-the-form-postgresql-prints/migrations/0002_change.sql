ALTER TABLE probe.things DROP CONSTRAINT things_kind_check;
ALTER TABLE probe.things ADD CONSTRAINT things_kind_check CHECK (kind = ANY (ARRAY['a', 'b', 'c'])) NOT VALID;
