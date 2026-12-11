CREATE TABLE probe.parents (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT parents_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.parents');

CREATE TABLE probe.children (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    parent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT children_pkey PRIMARY KEY (org_id, id)
);

ALTER TABLE probe.children ADD CONSTRAINT children_parent_fkey FOREIGN KEY (org_id, parent_id) REFERENCES probe.parents (org_id, id);

SELECT kernel.wall('probe.children');
