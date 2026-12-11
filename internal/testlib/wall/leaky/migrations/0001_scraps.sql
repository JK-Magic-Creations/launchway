-- A deliberately leaky module, for the tests of the wall suite only: its table has the Organization column but was never
-- walled (no kernel.wall call), so the database does not hide one Organization's rows from another. The migration check
-- would refuse it; it is not in any list the check reads.
CREATE TABLE leaky.scraps (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    CONSTRAINT scraps_pkey PRIMARY KEY (org_id, id)
);
