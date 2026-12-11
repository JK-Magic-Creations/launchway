CREATE SCHEMA probe;

CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    n bigint NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, n)
);

ALTER TABLE probe.things ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe.things FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON probe.things USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
