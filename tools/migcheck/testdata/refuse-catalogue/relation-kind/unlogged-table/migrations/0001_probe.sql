CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');

CREATE UNLOGGED TABLE probe.scratch (org_id uuid NOT NULL, id uuid NOT NULL, CONSTRAINT scratch_pkey PRIMARY KEY (org_id, id));
SELECT kernel.wall('probe.scratch');
