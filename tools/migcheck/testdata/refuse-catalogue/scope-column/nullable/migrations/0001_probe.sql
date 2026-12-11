CREATE TABLE probe.things (
    org_id uuid,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (id)
);

SELECT kernel.wall('probe.things');
