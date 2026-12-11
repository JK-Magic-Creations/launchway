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
