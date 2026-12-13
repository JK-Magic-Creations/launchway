ALTER TABLE probe.things ADD COLUMN a int4[];

ALTER TABLE probe.things ADD CONSTRAINT things_a_check CHECK ((a || ARRAY[1]) <> ARRAY[1]) NOT VALID;
