CREATE TABLE probe.p_default PARTITION OF probe.p DEFAULT;
SELECT kernel.wall('probe.p_default');
