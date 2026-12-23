-- The batch of the sweep as 0004_sweep_batch.sql made it, put back over the newer one: what a cell runs between a rollout and
-- the migrations that remove.
CREATE OR REPLACE FUNCTION kernel.sweep_batch(target_schema text, target_table text, batch_size integer) RETURNS bigint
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
