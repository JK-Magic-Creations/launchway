CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    closed timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');
