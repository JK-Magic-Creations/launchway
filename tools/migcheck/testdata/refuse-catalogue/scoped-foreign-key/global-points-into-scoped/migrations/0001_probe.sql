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

CREATE TABLE probe.registry (
    id uuid NOT NULL,
    parent_org_id uuid NOT NULL,
    parent_id uuid NOT NULL,
    CONSTRAINT registry_pkey PRIMARY KEY (id),
    CONSTRAINT registry_parent_fkey FOREIGN KEY (parent_org_id, parent_id) REFERENCES probe.parents (org_id, id)
);

CREATE INDEX registry_parent_org_id_parent_id_idx ON probe.registry (parent_org_id, parent_id);
