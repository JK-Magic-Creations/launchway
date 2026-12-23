-- The deletion sweep's batch of a table that refers to itself. Which rows a batch may take matters there: a batch of any rows could
-- remove one that a row left behind refers to, so such a table was emptied in one statement, which an Organization with very many
-- rows of it never finished inside a transaction's time. A batch of such a table now removes rows no other row of it refers to,
-- then those that are free once these are gone, up to the batch. It returns fewer when none is free: rows that refer to each other
-- in a circle never are, and the caller removes what is left with a batch of every row, as before.
--
-- The keys are read from the catalog: every key of the table to itself that does not cascade, on all its columns. A row that
-- refers to itself holds nobody back. A batch of 2147483647 rows, which is every row, is one statement for any table, as it was, so
-- a server of the build before this one, which empties such a table that way, works beside this function.
--
-- A removing file, for it replaces a function: it is applied after the rollout. Until then a batch of the new build may take a row
-- another refers to; the database refuses that, and the sweep goes on with one statement, as before.
--
-- Everything else is as it was: the rights of the caller, a bound Organization that is being deleted, its lock held exclusively.
CREATE OR REPLACE FUNCTION kernel.sweep_batch(target_schema text, target_table text, batch_size integer) RETURNS bigint
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $sweep$
DECLARE
    org uuid := nullif(current_setting('launchway.org', true), '')::uuid;
    rel regclass := to_regclass(format('%I.%I', target_schema, target_table));
    current_state text;
    free text;
    step bigint;
    removed bigint := 0;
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
    IF batch_size < 2147483647 THEN
        SELECT string_agg(format('NOT EXISTS (SELECT 1 FROM %s c WHERE %s AND (c.org_id, c.id) <> (p.org_id, p.id))', rel,
                   (SELECT string_agg(format('c.%I = p.%I', ca.attname, pa.attname), ' AND ' ORDER BY u.n)
                    FROM unnest(k.conkey, k.confkey) WITH ORDINALITY AS u(child, parent, n)
                    JOIN pg_attribute ca ON ca.attrelid = k.conrelid AND ca.attnum = u.child
                    JOIN pg_attribute pa ON pa.attrelid = k.confrelid AND pa.attnum = u.parent)), ' AND ' ORDER BY k.conname)
        INTO free
        FROM pg_constraint k
        WHERE k.contype = 'f' AND k.conrelid = rel AND k.confrelid = rel AND k.confdeltype <> 'c' AND k.conparentid = 0;
    END IF;
    IF free IS NULL THEN
        EXECUTE format('DELETE FROM %s WHERE (org_id, id) IN (SELECT org_id, id FROM %s WHERE org_id = $1 ORDER BY id LIMIT $2)', rel, rel)
            USING org, batch_size;
        GET DIAGNOSTICS removed = ROW_COUNT;
        RETURN removed;
    END IF;
    LOOP
        EXECUTE format('DELETE FROM %s WHERE (org_id, id) IN (SELECT p.org_id, p.id FROM %s p WHERE p.org_id = $1 AND %s LIMIT $2)', rel, rel, free)
            USING org, batch_size - removed;
        GET DIAGNOSTICS step = ROW_COUNT;
        removed := removed + step;
        EXIT WHEN step = 0 OR removed >= batch_size;
    END LOOP;
    RETURN removed;
END
$sweep$;
