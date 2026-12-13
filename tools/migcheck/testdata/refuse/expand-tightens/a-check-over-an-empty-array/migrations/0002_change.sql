ALTER TABLE probe.things ADD COLUMN a int4;

ALTER TABLE probe.things ADD CONSTRAINT things_a_check CHECK (a = ANY ('{}'::int4[])) NOT VALID;
