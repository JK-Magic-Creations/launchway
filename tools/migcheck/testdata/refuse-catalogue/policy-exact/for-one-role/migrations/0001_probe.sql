CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

ALTER TABLE probe.things ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe.things FORCE ROW LEVEL SECURITY;
CREATE POLICY org_wall ON probe.things TO lw_app USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid) WITH CHECK (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
