-- The function of the check at commit replaced in place by one that never refuses: every trigger is as kernel.wall made it, and
-- none would refuse anything. The end check of units refuses to start on a database that has one.
CREATE OR REPLACE FUNCTION kernel.unit_commit() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $commit$
BEGIN
    RETURN NULL;
END;
$commit$;
