-- The deletion sweep's one statement: removes one batch of the rows of the Organization the transaction is bound to from
-- one table, by (org_id, id), and says how many it removed. The table is named by schema and name (found in the catalogue by
-- the tenancy part), never a cascade: a cascade deletes in one transaction under locks, with no way to stop it or to resume it.
--
-- It runs with the rights of the caller, so row-level security applies to it as to any statement: it can remove rows of the
-- bound Organization and no others. It refuses a table without the scope column and an id, and a session bound to no
-- Organization.
CREATE FUNCTION kernel.sweep_batch(target_schema text, target_table text, batch_size integer) RETURNS bigint
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $sweep$
DECLARE
    org uuid := nullif(current_setting('launchway.org', true), '')::uuid;
    rel regclass := to_regclass(format('%I.%I', target_schema, target_table));
    removed bigint;
BEGIN
    IF org IS NULL THEN
        RAISE EXCEPTION 'kernel.sweep_batch: no Organization bound';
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
