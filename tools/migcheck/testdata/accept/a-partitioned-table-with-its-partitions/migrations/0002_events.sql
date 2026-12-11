CREATE TABLE probe.events (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    happened_at timestamptz NOT NULL,
    CONSTRAINT events_pkey PRIMARY KEY (org_id, id, happened_at)
) PARTITION BY RANGE (happened_at);

CREATE TABLE probe.events_2026 PARTITION OF probe.events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');

CREATE TABLE probe.events_2027 PARTITION OF probe.events FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');

SELECT kernel.wall('probe.events');

SELECT kernel.wall('probe.events_2026');

SELECT kernel.wall('probe.events_2027');
