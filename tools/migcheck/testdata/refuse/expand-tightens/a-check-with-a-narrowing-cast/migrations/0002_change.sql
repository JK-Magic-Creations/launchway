ALTER TABLE probe.things ADD COLUMN n int4 DEFAULT 40000;

ALTER TABLE probe.things ADD CONSTRAINT things_n_check CHECK (n::int2 > 0) NOT VALID;
