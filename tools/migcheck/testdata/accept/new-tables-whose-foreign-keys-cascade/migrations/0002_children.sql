CREATE TABLE probe.kinds (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT kinds_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.kinds');

CREATE TABLE probe.children (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    thing_id uuid NOT NULL,
    other_thing_id uuid,
    kind_id uuid NOT NULL,
    CONSTRAINT children_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT children_thing_fkey FOREIGN KEY (org_id, thing_id) REFERENCES probe.things (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT children_other_thing_fkey FOREIGN KEY (org_id, other_thing_id) REFERENCES probe.things (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT children_kind_fkey FOREIGN KEY (org_id, kind_id) REFERENCES probe.kinds (org_id, id)
);

CREATE INDEX children_org_id_thing_id_idx ON probe.children (org_id, thing_id);

CREATE INDEX children_org_id_other_thing_id_idx ON probe.children (org_id, other_thing_id);

CREATE INDEX children_org_id_kind_id_idx ON probe.children (org_id, kind_id);

SELECT kernel.wall('probe.children');
