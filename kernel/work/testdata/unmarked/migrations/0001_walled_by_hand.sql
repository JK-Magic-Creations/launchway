-- A table walled by hand, without kernel.wall: row-level security and the policy, and none of the triggers of the mark of a write.
-- The migration check refuses it; the end check of units refuses to start on a database that has one.
CREATE TABLE unmarked.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
ALTER TABLE unmarked.things ENABLE ROW LEVEL SECURITY;
ALTER TABLE unmarked.things FORCE ROW LEVEL SECURITY;
CREATE POLICY org_wall ON unmarked.things USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid) WITH CHECK (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
