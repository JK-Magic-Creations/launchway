CREATE TABLE probe.children (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    thing_id uuid,
    CONSTRAINT children_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT children_thing_fkey FOREIGN KEY (org_id, thing_id) REFERENCES probe.things (org_id, id) ON DELETE SET NULL
);

CREATE INDEX children_org_id_thing_id_idx ON probe.children (org_id, thing_id);

SELECT kernel.wall('probe.children');
