CREATE TABLE probe.events_2028 PARTITION OF probe.events FOR VALUES FROM ('2028-01-01') TO ('2029-01-01');

SELECT kernel.wall('probe.events_2028');
