-- The rights only the kernel's own schema has, run by the migration runner after the grants on that schema. The ledger is
-- written by the owner login only.
REVOKE INSERT, UPDATE, DELETE ON kernel.schema_migrations FROM {{.App}};
-- The functions the application executes, all of them the kernel's own: the door for writers, and the deletion sweep's
-- batch. Both run with the caller's rights (the wall applies to them) and are listed in the login check (pinnedFunctions).
-- They are made by later migrations than the first, so each is granted once it exists.
DO $grant$
BEGIN
    IF to_regprocedure('kernel.bind_for_write(text, uuid)') IS NOT NULL THEN
        GRANT EXECUTE ON FUNCTION kernel.bind_for_write(text, uuid) TO {{.App}};
    END IF;
    IF to_regprocedure('kernel.sweep_batch(text, text, integer)') IS NOT NULL THEN
        GRANT EXECUTE ON FUNCTION kernel.sweep_batch(text, text, integer) TO {{.App}};
    END IF;
END
$grant$;
