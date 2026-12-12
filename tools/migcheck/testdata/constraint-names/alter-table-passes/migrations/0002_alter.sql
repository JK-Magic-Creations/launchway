-- Written add first, carried out drop first: the new CHECK takes the name of the one dropped.
ALTER TABLE probe.t ADD CHECK (v > 1), DROP CONSTRAINT t_v_check;
ALTER TABLE probe.t ADD COLUMN w int CHECK (w > 0) UNIQUE, ADD CHECK (w < 9), ADD UNIQUE (w);
CREATE INDEX ON probe.t (w);
CREATE INDEX ON probe.t (v, w);
ALTER TABLE probe.t ADD CHECK (v < 50) NOT VALID;
