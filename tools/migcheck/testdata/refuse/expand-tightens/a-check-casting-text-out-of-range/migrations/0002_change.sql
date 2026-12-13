ALTER TABLE probe.things ADD COLUMN n text DEFAULT '3000000000';

ALTER TABLE probe.things ADD CONSTRAINT things_n_check CHECK (n::int4 > 0) NOT VALID;
