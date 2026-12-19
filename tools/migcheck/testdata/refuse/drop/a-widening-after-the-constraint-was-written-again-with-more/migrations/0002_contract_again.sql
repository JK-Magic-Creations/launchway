ALTER TABLE probe.things DROP CONSTRAINT things_kind_check;
ALTER TABLE probe.things ADD CONSTRAINT things_kind_check CHECK (kind IN ('a', 'b') AND length(kind) < 3) NOT VALID;
ALTER TABLE probe.things VALIDATE CONSTRAINT things_kind_check;
