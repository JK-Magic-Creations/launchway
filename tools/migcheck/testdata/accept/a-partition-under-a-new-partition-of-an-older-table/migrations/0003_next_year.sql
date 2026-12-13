CREATE TABLE probe.events_2027 PARTITION OF probe.events FOR VALUES FROM ('2027-01-01') TO ('2028-01-01') PARTITION BY RANGE (happened_at);

CREATE TABLE probe.events_2027_h1 PARTITION OF probe.events_2027 FOR VALUES FROM ('2027-01-01') TO ('2027-07-01');

CREATE TABLE probe.events_2027_h2 PARTITION OF probe.events_2027 FOR VALUES FROM ('2027-07-01') TO ('2028-01-01');

SELECT kernel.wall('probe.events_2027');

SELECT kernel.wall('probe.events_2027_h1');

SELECT kernel.wall('probe.events_2027_h2');
