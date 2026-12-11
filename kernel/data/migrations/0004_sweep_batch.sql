-- The Organization's door for writers, in one round trip: asserts nothing (the data layer did), binds the transaction to
-- the Organization, takes the lock that holds its state still while the transaction writes, and says what state it is in.
-- No row, no binding. (The cell never changes, so the caller reads it with the same statement, outside the function.)
--
-- The lock is an advisory lock keyed by the Organization, shared for writers; a state change and the sweep take the same
-- key exclusively, so they wait for the writers already running and every writer after them sees the new state. At READ
-- COMMITTED each statement of this function sees what is committed when it starts, so the state is read after the lock is
-- held. At REPEATABLE READ and SERIALIZABLE the snapshot was taken before the lock and could be stale, so the function takes a
-- row lock instead: a row that changed since the snapshot ends the transaction with a serialization failure, which is safe.
CREATE FUNCTION kernel.bind_for_write(setting text, org uuid) RETURNS text
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $bind$
DECLARE
    current_state text;
BEGIN
    IF current_setting('transaction_isolation') = 'read committed' THEN
        PERFORM pg_advisory_xact_lock_shared(hashtextextended('launchway.organization:' || org::text, 0));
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

-- The deletion sweep's one statement: removes one batch of the rows of the Organization the transaction is bound to from
-- one table, by (org_id, id), and says how many it removed. The table is named by schema and name (found in the catalogue by
-- the tenancy part), never a cascade: a cascade deletes in one transaction under locks, with no way to stop it or to resume it.
--
-- It runs with the rights of the caller, so row-level security applies to it as to any statement: it can remove rows of the
-- bound Organization and no others. It refuses a session bound to no Organization, a table without the scope column and an
-- id, and an Organization that is not being deleted: it takes the Organization's lock exclusively (so a state change cannot
-- interleave) and reads the state under it.
CREATE FUNCTION kernel.sweep_batch(target_schema text, target_table text, batch_size integer) RETURNS bigint
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $sweep$
DECLARE
    org uuid := nullif(current_setting('launchway.org', true), '')::uuid;
    rel regclass := to_regclass(format('%I.%I', target_schema, target_table));
    current_state text;
    removed bigint;
BEGIN
    IF org IS NULL THEN
        RAISE EXCEPTION 'kernel.sweep_batch: no Organization bound';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('launchway.organization:' || org::text, 0));
    SELECT o.state INTO current_state FROM kernel.organizations o WHERE o.id = org;
    IF current_state IS DISTINCT FROM 'deleting' THEN
        RAISE EXCEPTION 'kernel.sweep_batch: the Organization is not being deleted';
    END IF;
    IF rel IS NULL THEN
        RAISE EXCEPTION 'kernel.sweep_batch: no table %.%', target_schema, target_table;
    END IF;
    IF batch_size < 1 THEN
        RAISE EXCEPTION 'kernel.sweep_batch: the batch must hold at least one row';
    END IF;
    IF (SELECT count(*) FROM pg_attribute WHERE attrelid = rel AND attname IN ('org_id', 'id') AND attnum > 0 AND NOT attisdropped) <> 2 THEN
        RAISE EXCEPTION 'kernel.sweep_batch: % has no org_id and id', rel;
    END IF;
    EXECUTE format('DELETE FROM %s WHERE (org_id, id) IN (SELECT org_id, id FROM %s WHERE org_id = $1 ORDER BY id LIMIT $2)', rel, rel)
        USING org, batch_size;
    GET DIAGNOSTICS removed = ROW_COUNT;
    RETURN removed;
END
$sweep$;
