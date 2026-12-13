-- A partitioned table walled by kernel.wall with a partition that was not: a partition holds its own rows, and one without its
-- marks and its check at commit is written through unseen. The end check of units refuses to start on a database that has one.
CREATE TABLE unwalledpartition.events (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    at timestamptz NOT NULL,
    CONSTRAINT events_pkey PRIMARY KEY (org_id, id, at)
) PARTITION BY RANGE (at);
CREATE TABLE unwalledpartition.events_2026 PARTITION OF unwalledpartition.events FOR VALUES FROM ('2026-01-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
SELECT kernel.wall('unwalledpartition.events');
