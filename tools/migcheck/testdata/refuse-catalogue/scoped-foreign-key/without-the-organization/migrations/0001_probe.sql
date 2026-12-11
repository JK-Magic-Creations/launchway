CREATE SCHEMA IF NOT EXISTS probe;

CREATE TABLE probe.parents (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT parents_pkey PRIMARY KEY (org_id, id)
);

ALTER TABLE probe.parents ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe.parents FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON probe.parents USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid);

CREATE SCHEMA IF NOT EXISTS probe;

CREATE TABLE probe.children (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    parent_org_id uuid,
    parent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT children_pkey PRIMARY KEY (org_id, id)
);

ALTER TABLE probe.children ADD CONSTRAINT children_parent_fkey FOREIGN KEY (parent_org_id, parent_id) REFERENCES probe.parents (org_id, id);
CREATE INDEX children_parent_org_id_parent_id_idx ON probe.children (parent_org_id, parent_id);

ALTER TABLE probe.children ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe.children FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON probe.children USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
