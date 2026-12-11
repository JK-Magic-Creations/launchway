CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    n bigint NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, n)
);

SELECT kernel.wall('probe.things');
