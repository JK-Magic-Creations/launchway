-- A second policy on a table behind the wall that lets every row through: row-level security is on and forced, and the wall's own
-- policy is there. The end check of units refuses to start on a database that has one.
CREATE TABLE extrapolicy.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('extrapolicy.things');
CREATE POLICY open ON extrapolicy.things AS PERMISSIVE FOR ALL TO PUBLIC USING (true) WITH CHECK (true);
