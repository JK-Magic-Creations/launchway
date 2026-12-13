CREATE TABLE probe.children (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    thing_id uuid,
    CONSTRAINT children_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT children_thing_fkey FOREIGN KEY (org_id, thing_id) REFERENCES probe.things (org_id, id) ON DELETE CASCADE
);

CREATE INDEX children_org_id_thing_id_idx ON probe.children (org_id, thing_id);

SELECT kernel.wall('probe.children');

CREATE TABLE probe.grandchildren (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    child_id uuid NOT NULL,
    CONSTRAINT grandchildren_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT grandchildren_child_fkey FOREIGN KEY (org_id, child_id) REFERENCES probe.children (org_id, id)
);

CREATE INDEX grandchildren_org_id_child_id_idx ON probe.grandchildren (org_id, child_id);

SELECT kernel.wall('probe.grandchildren');
