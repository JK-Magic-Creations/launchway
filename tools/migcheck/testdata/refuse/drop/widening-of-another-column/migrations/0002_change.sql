ALTER TABLE probe.things DROP CONSTRAINT things_kind_check;
ALTER TABLE probe.things ADD CONSTRAINT things_kind_check CHECK (other IN ('a', 'b', 'c')) NOT VALID;
