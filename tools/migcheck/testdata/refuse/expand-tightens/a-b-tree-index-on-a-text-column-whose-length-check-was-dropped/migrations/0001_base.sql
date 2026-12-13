CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    slug text NOT NULL,
    note text,
    n int4,
    payload jsonb,
    label text,
    tags text[],
    CHECK (length(label) <= 100),
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

CREATE UNIQUE INDEX t_slug_key ON probe.t (org_id, slug);

SELECT kernel.wall('probe.t');

CREATE TABLE probe.p (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    at timestamptz NOT NULL,
    size int4,
    CONSTRAINT p_pkey PRIMARY KEY (org_id, id, at)
) PARTITION BY RANGE (at);

CREATE TABLE probe.p_2026 PARTITION OF probe.p FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');

SELECT kernel.wall('probe.p');

SELECT kernel.wall('probe.p_2026');
