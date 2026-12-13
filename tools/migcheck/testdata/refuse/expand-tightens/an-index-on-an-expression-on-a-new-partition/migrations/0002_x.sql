CREATE TABLE probe.p_2027 PARTITION OF probe.p FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');
SELECT kernel.wall('probe.p_2027');
CREATE INDEX p_2027_x ON probe.p_2027 ((100 / size));
