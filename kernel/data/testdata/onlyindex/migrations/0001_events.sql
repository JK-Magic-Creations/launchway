CREATE TABLE probe.events (
    id uuid NOT NULL,
    at timestamptz NOT NULL
) PARTITION BY RANGE (at);

CREATE TABLE probe.events_a PARTITION OF probe.events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');

CREATE INDEX events_at_idx ON ONLY probe.events (at);
