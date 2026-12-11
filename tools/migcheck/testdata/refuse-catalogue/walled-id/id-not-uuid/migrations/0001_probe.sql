CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id text NOT NULL,
    name text NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');
