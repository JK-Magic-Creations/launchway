CREATE SCHEMA probe;

CREATE TABLE probe.things (
    org_id uuid,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (id)
);

ALTER TABLE probe.things ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe.things FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON probe.things USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
