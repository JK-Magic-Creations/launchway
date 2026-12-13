CREATE TABLE probe.events_2027 PARTITION OF probe.events (CONSTRAINT events_2027_check CHECK (happened_at IS NOT NULL)) FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');

SELECT kernel.wall('probe.events_2027');
