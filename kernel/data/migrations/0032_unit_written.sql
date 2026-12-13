-- The mark of a write behind the wall. Every table of an Organization gets, with its row-level security, the triggers that run
-- once for each statement that inserts, updates or deletes rows of it (COPY into it too) or truncates it, however the statement
-- reached it: a query, a cascade, another trigger, a function. When the statement wrote a row (its transition table holds one) or
-- truncated the table, the trigger adds the name of the table (of the root, for a partition) to a transaction-local setting of the
-- kernel's namespace, which the end of a unit of work reads in one statement: a unit that recorded nothing and wrote a table
-- behind the wall that is not bookkeeping is refused. A statement that matched no row leaves no mark. The setting lives as long as
-- the transaction (a write rolled back to a save point takes its mark with it), so nothing carries over to the next transaction on
-- the connection. Only this function sets it: the migration check refuses, in every query, a set_config whose name is not a
-- literal on the list of the query's kind (no module's query may set or read a setting of the kernel's namespace), and a trigger
-- function cannot be called but as a trigger.
CREATE FUNCTION kernel.unit_written() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $written$
DECLARE
    seen text;
BEGIN
    IF TG_OP <> 'TRUNCATE' THEN
        PERFORM FROM written LIMIT 1;
        IF NOT FOUND THEN
            RETURN NULL;
        END IF;
    END IF;
    seen := current_setting('launchway.unit_written', true);
    IF seen IS NULL OR seen = '' THEN
        PERFORM set_config('launchway.unit_written', TG_ARGV[0], true);
    ELSIF strpos(',' || seen || ',', ',' || TG_ARGV[0] || ',') = 0 THEN
        PERFORM set_config('launchway.unit_written', seen || ',' || TG_ARGV[0], true);
    END IF;
    RETURN NULL;
END
$written$;

-- The wall now walls and marks: row-level security enabled and forced, the one policy, and the four triggers of the mark, which
-- name the table's root. A table walled before this migration has its policy already, and gets the triggers: the calls below.
CREATE OR REPLACE FUNCTION kernel.wall(target text) RETURNS void
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $wall$
DECLARE
    rel regclass := to_regclass(target);
    root regclass;
BEGIN
    IF rel IS NULL THEN
        RAISE EXCEPTION 'kernel.wall: no table %', target;
    END IF;
    root := coalesce(pg_partition_root(rel), rel);
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', rel);
    EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', rel);
    IF NOT EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = rel AND p.polname = 'org_wall') THEN
        EXECUTE format(
            'CREATE POLICY org_wall ON %s AS PERMISSIVE FOR ALL TO PUBLIC '
            'USING (org_id = nullif(current_setting(''launchway.org'', true), '''')::uuid) '
            'WITH CHECK (org_id = nullif(current_setting(''launchway.org'', true), '''')::uuid)', rel);
    END IF;
    EXECUTE format('CREATE OR REPLACE TRIGGER unit_written_insert AFTER INSERT ON %s REFERENCING NEW TABLE AS written '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    EXECUTE format('CREATE OR REPLACE TRIGGER unit_written_update AFTER UPDATE ON %s REFERENCING NEW TABLE AS written '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    EXECUTE format('CREATE OR REPLACE TRIGGER unit_written_delete AFTER DELETE ON %s REFERENCING OLD TABLE AS written '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    EXECUTE format('CREATE OR REPLACE TRIGGER unit_written_truncate AFTER TRUNCATE ON %s '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
END
$wall$;

SELECT kernel.wall('kernel.members');
SELECT kernel.wall('kernel.invitations');
SELECT kernel.wall('kernel.blob_candidates');
SELECT kernel.wall('kernel.blob_holds');
SELECT kernel.wall('kernel.blob_objects');
SELECT kernel.wall('kernel.blob_parts');
SELECT kernel.wall('kernel.blob_placements');
SELECT kernel.wall('kernel.blob_quota_changes');
SELECT kernel.wall('kernel.blob_quota_slices');
SELECT kernel.wall('kernel.blob_quota_totals');
SELECT kernel.wall('kernel.blob_refs');
SELECT kernel.wall('kernel.blob_sessions');
SELECT kernel.wall('kernel.idempotency_keys');
SELECT kernel.wall('kernel.jobs');
SELECT kernel.wall('kernel.organization_limits');
SELECT kernel.wall('kernel.organization_profiles');
SELECT kernel.wall('kernel.org_keys');
SELECT kernel.wall('kernel.record_entries');
SELECT kernel.wall('kernel.record_entries_2026_12');
SELECT kernel.wall('kernel.record_entries_2027_01');
SELECT kernel.wall('kernel.record_entries_2027_02');
SELECT kernel.wall('kernel.record_entries_2027_03');
SELECT kernel.wall('kernel.record_entries_2027_04');
SELECT kernel.wall('kernel.record_entries_2027_05');
SELECT kernel.wall('kernel.record_entries_2027_06');
SELECT kernel.wall('kernel.record_entries_2027_07');
SELECT kernel.wall('kernel.record_entries_2027_08');
SELECT kernel.wall('kernel.record_entries_2027_09');
SELECT kernel.wall('kernel.record_entries_2027_10');
SELECT kernel.wall('kernel.record_entries_2027_11');
SELECT kernel.wall('kernel.record_entries_2027_12');
SELECT kernel.wall('kernel.record_entries_2028_01');
SELECT kernel.wall('kernel.record_entries_2028_02');
SELECT kernel.wall('kernel.record_entries_2028_03');
SELECT kernel.wall('kernel.record_entries_2028_04');
SELECT kernel.wall('kernel.record_entries_2028_05');
SELECT kernel.wall('kernel.record_entries_2028_06');
SELECT kernel.wall('kernel.record_entries_2028_07');
SELECT kernel.wall('kernel.record_entries_2028_08');
SELECT kernel.wall('kernel.record_entries_2028_09');
SELECT kernel.wall('kernel.record_entries_2028_10');
SELECT kernel.wall('kernel.record_entries_2028_11');
SELECT kernel.wall('kernel.record_private');
SELECT kernel.wall('kernel.record_private_2026_12');
SELECT kernel.wall('kernel.record_private_2027_01');
SELECT kernel.wall('kernel.record_private_2027_02');
SELECT kernel.wall('kernel.record_private_2027_03');
SELECT kernel.wall('kernel.record_private_2027_04');
SELECT kernel.wall('kernel.record_private_2027_05');
SELECT kernel.wall('kernel.record_private_2027_06');
SELECT kernel.wall('kernel.record_private_2027_07');
SELECT kernel.wall('kernel.record_private_2027_08');
SELECT kernel.wall('kernel.record_private_2027_09');
SELECT kernel.wall('kernel.record_private_2027_10');
SELECT kernel.wall('kernel.record_private_2027_11');
SELECT kernel.wall('kernel.record_private_2027_12');
SELECT kernel.wall('kernel.record_private_2028_01');
SELECT kernel.wall('kernel.record_private_2028_02');
SELECT kernel.wall('kernel.record_private_2028_03');
SELECT kernel.wall('kernel.record_private_2028_04');
SELECT kernel.wall('kernel.record_private_2028_05');
SELECT kernel.wall('kernel.record_private_2028_06');
SELECT kernel.wall('kernel.record_private_2028_07');
SELECT kernel.wall('kernel.record_private_2028_08');
SELECT kernel.wall('kernel.record_private_2028_09');
SELECT kernel.wall('kernel.record_private_2028_10');
SELECT kernel.wall('kernel.record_private_2028_11');
