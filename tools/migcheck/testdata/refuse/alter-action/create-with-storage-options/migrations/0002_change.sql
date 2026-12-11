CREATE TABLE probe.more (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT more_pkey PRIMARY KEY (org_id, id)
) WITH (fillfactor = 70);

SELECT kernel.wall('probe.more');
