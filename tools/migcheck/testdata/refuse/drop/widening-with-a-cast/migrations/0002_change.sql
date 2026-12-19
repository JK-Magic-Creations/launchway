ALTER TABLE probe.things DROP CONSTRAINT things_kind_check;
ALTER TABLE probe.things ADD CONSTRAINT things_kind_check CHECK (kind IN ('a'::text, 'b', 'c')) NOT VALID;
