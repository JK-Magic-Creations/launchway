CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    made_at timestamptz NOT NULL,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.t');
