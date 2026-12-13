ALTER TABLE probe.things ADD COLUMN n int4 DEFAULT '05';

ALTER TABLE probe.things ADD CONSTRAINT things_n_check CHECK (n <> '5') NOT VALID;
