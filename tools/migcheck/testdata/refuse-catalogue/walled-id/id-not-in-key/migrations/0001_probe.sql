CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, name)
);

SELECT kernel.wall('probe.things');
