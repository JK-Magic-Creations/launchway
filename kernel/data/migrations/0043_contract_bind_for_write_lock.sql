-- The writers' door takes the Organization's shared lock at every isolation level, not only at READ COMMITTED.
--
-- At REPEATABLE READ and SERIALIZABLE the door took only a share lock on the row of the Organization. A state change takes the
-- advisory lock exclusively and then updates that row; the row lock does not queue new share lockers behind a waiting update, so
-- under a steady stream of writers at those levels the update could wait until its statement timeout. The advisory lock does
-- queue them: once a change waits for it, no new writer takes the shared lock before the change is made.
--
-- The row is still read with FOR SHARE at those levels, and it is read after the lock is held: a row that changed since the
-- snapshot of the transaction ends it with a serialization failure, which a writer that may run again does, and sees the new
-- state on its next run. A writer that waits for the lock longer than the lock timeout is refused with a lock timeout and
-- commits nothing.
CREATE OR REPLACE FUNCTION kernel.bind_for_write(setting text, org uuid) RETURNS text
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $bind$
DECLARE
    current_state text;
BEGIN
    PERFORM pg_advisory_xact_lock_shared(hashtextextended('launchway.organization:' || org::text, 0));
    IF current_setting('transaction_isolation') = 'read committed' THEN
        SELECT o.state INTO current_state FROM kernel.organizations o WHERE o.id = org;
    ELSE
        SELECT o.state INTO current_state FROM kernel.organizations o WHERE o.id = org FOR SHARE;
    END IF;
    IF current_state IS NOT NULL THEN
        PERFORM set_config(setting, org::text, true);
    END IF;
    RETURN current_state;
END
$bind$;
