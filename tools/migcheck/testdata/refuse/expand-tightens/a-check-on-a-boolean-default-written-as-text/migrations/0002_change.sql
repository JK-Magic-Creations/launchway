ALTER TABLE probe.things ADD COLUMN flag bool DEFAULT 'yes';

ALTER TABLE probe.things ADD CONSTRAINT things_flag_check CHECK (flag <> 'true') NOT VALID;
