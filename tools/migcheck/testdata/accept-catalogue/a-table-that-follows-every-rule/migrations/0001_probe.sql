CREATE SCHEMA IF NOT EXISTS probe;

CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    state text NOT NULL,
    is_open boolean NOT NULL DEFAULT true,
    due_on date,
    wait_ms bigint,
    parent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

ALTER TABLE probe.things ADD CONSTRAINT things_state_check CHECK (state IN ('new', 'done'));
ALTER TABLE probe.things ADD CONSTRAINT things_parent_id_fkey FOREIGN KEY (org_id, parent_id) REFERENCES probe.things (org_id, id);
CREATE INDEX things_org_id_parent_id_idx ON probe.things (org_id, parent_id);
CREATE UNIQUE INDEX things_org_id_name_key ON probe.things (org_id, name);

ALTER TABLE probe.things ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe.things FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON probe.things USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
