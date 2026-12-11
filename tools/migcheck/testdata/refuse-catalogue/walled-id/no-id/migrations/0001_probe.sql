CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    thing_key uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, thing_key)
);

SELECT kernel.wall('probe.things');
