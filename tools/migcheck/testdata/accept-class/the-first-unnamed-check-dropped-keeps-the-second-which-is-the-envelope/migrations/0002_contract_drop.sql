-- The first unnamed CHECK on the column has the name without a suffix: the envelope CHECK, made second, stays.
ALTER TABLE probe.t DROP CONSTRAINT t_v_sealed_check;
