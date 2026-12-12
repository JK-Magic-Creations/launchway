-- A deliberately leaky module, for the tests of the wall suite only: its table has the Organization column but was never
-- walled (no kernel.wall call), so the database does not hide one Organization's rows from another. The migration check
-- would refuse it; it is not in any list the check reads.
CREATE TABLE leaky.scraps (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    CONSTRAINT scraps_pkey PRIMARY KEY (org_id, id)
);

-- A second leak: a walled table whose unique index leaves out the Organization. One Organization's insert of a name another
-- already holds fails, which tells it the other has that name (an existence oracle). The migration check refuses the index
-- (scoped-unique-index); the suite finds it by writing one Organization's values into the other's rows.
CREATE TABLE leaky.names (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT names_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT names_name_key UNIQUE (name)
);

SELECT kernel.wall('leaky.names');

-- A third: a helper table that holds a customer's data and has no Organization column at all, so nothing can wall it. The
-- migration check refuses it (scope-column) and so does the suite (no-scope-column).
CREATE TABLE leaky.helper_rows (
    id uuid NOT NULL,
    owner_tag text NOT NULL,
    body text NOT NULL,
    CONSTRAINT helper_rows_pkey PRIMARY KEY (id)
);

-- Three walled tables that are loose in exactly one way each, for the checks of the owner login: each has the wall's policy
-- and one more permissive policy of its own that opens one command (the migration check refuses a policy of its own).
-- loose_reads: a session bound to any Organization reads every row.
CREATE TABLE leaky.loose_reads (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    CONSTRAINT loose_reads_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('leaky.loose_reads');
CREATE POLICY loose_read ON leaky.loose_reads AS PERMISSIVE FOR SELECT TO PUBLIC
    USING (nullif(current_setting('launchway.org', true), '') IS NOT NULL);

-- loose_inserts: a session bound to any Organization inserts a row of any Organization.
CREATE TABLE leaky.loose_inserts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    CONSTRAINT loose_inserts_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('leaky.loose_inserts');
CREATE POLICY loose_insert ON leaky.loose_inserts AS PERMISSIVE FOR INSERT TO PUBLIC
    WITH CHECK (nullif(current_setting('launchway.org', true), '') IS NOT NULL);

-- loose_updates: a session bound to an Organization moves its own rows to any Organization.
CREATE TABLE leaky.loose_updates (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    CONSTRAINT loose_updates_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('leaky.loose_updates');
CREATE POLICY loose_update ON leaky.loose_updates AS PERMISSIVE FOR UPDATE TO PUBLIC
    USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid)
    WITH CHECK (nullif(current_setting('launchway.org', true), '') IS NOT NULL);
