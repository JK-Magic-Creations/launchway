CREATE TABLE probe.parents (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT parents_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.parents');
