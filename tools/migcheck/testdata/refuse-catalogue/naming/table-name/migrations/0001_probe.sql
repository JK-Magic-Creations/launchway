CREATE SCHEMA probe;

CREATE TABLE probe."Things" (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT "Things_pkey" PRIMARY KEY (org_id, id)
);

ALTER TABLE probe."Things" ENABLE ROW LEVEL SECURITY;
ALTER TABLE probe."Things" FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON probe."Things" USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
