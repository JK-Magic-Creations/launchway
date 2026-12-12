CREATE TABLE probe.t (
    v int CHECK (v > 0)
);
ALTER TABLE probe.t RENAME CONSTRAINT t_v_check TO t_v_old;
ALTER TABLE probe.t ADD CHECK (v < 9);
ALTER TABLE probe.t ADD CHECK (v < 8);
