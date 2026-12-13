CREATE TABLE probe.events_2027 PARTITION OF probe.events FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');

CREATE UNIQUE INDEX events_2027_happened_at_key ON probe.events_2027 (happened_at);

SELECT kernel.wall('probe.events_2027');
