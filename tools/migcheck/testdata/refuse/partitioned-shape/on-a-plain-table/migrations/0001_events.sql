CREATE TABLE probe.events (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    happened_at timestamptz NOT NULL,
    name text NOT NULL,
    note text,
    CONSTRAINT events_pkey PRIMARY KEY (org_id, id, happened_at),
    CONSTRAINT events_name_check CHECK (length(name) <= 200)
) PARTITION BY RANGE (happened_at);

CREATE TABLE probe.events_2026 PARTITION OF probe.events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');

CREATE TABLE probe.events_2027 PARTITION OF probe.events FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');

CREATE INDEX events_org_id_happened_at_idx ON probe.events (org_id, happened_at);

SELECT kernel.wall('probe.events');

SELECT kernel.wall('probe.events_2026');

SELECT kernel.wall('probe.events_2027');
CREATE TABLE probe.things (org_id uuid NOT NULL, id uuid NOT NULL, name text NOT NULL, CONSTRAINT things_pkey PRIMARY KEY (org_id, id));

SELECT kernel.wall('probe.things');
