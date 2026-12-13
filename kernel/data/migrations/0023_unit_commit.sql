-- The check of a unit at its commit. A unit's transaction that wrote a row of a table behind the wall that is not bookkeeping,
-- and wrote no entry of the ledger, does not commit: the database refuses the COMMIT itself, whatever the code that ran in the
-- transaction did or said. Three marks, each a transaction-local setting that only these functions set (the migration check
-- refuses a query that names one):
--
-- * the mark of the writes (launchway.unit_written): every table behind the wall a statement wrote, as before;
-- * the mark of the unrecorded writes (launchway.unit_unrecorded): in a transaction bound to an Organization, the tables written
--   that need an entry. The ledger itself needs none (its rows are the record), a table the binding names as bookkeeping
--   (launchway.unit_kept) needs none, and neither does a delete while the bound Organization is being deleted (its erasure). Only a
--   binding that says the transaction is a unit of work's (launchway.unit = 'on') is checked: the kernel's own work records what
--   it records itself, and a unit of work begins only on a transaction bound so;
-- * the mark of the record (launchway.unit_recorded): set when a statement writes an entry of the ledger that is not the entry
--   that ends a call.
--
-- The check runs once, at COMMIT: every table behind the wall that holds rows carries a deferred constraint trigger, whose WHEN
-- queues the check for the first row the transaction writes and for no other (it compares the queued mark with its new value as
-- it sets it), so the check costs one call for each transaction that writes and nothing for each further row. A write rolled
-- back to a save point takes its marks and its queued check with it. A truncation (which only the owner may run) queues no check.
CREATE OR REPLACE FUNCTION kernel.unit_written() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $written$
DECLARE
    seen text;
    kept text;
    org uuid;
BEGIN
    IF TG_OP <> 'TRUNCATE' THEN
        PERFORM FROM written LIMIT 1;
        IF NOT FOUND THEN
            RETURN NULL;
        END IF;
    END IF;
    seen := coalesce(current_setting('launchway.unit_written', true), '');
    IF strpos(',' || seen || ',', ',' || TG_ARGV[0] || ',') = 0 THEN
        PERFORM set_config('launchway.unit_written', ltrim(seen || ',' || TG_ARGV[0], ','), true);
    END IF;
    IF nullif(current_setting('launchway.org', true), '') IS NULL OR current_setting('launchway.unit', true) IS DISTINCT FROM 'on' THEN
        RETURN NULL;
    END IF;
    IF TG_ARGV[0] IN ('kernel.record_entries', 'kernel.record_private') THEN
        RETURN NULL;
    END IF;
    kept := coalesce(current_setting('launchway.unit_kept', true), '');
    IF strpos(',' || kept || ',', ',' || TG_ARGV[0] || ',') > 0 THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        org := nullif(current_setting('launchway.org', true), '')::uuid;
        IF EXISTS (SELECT FROM kernel.organizations o WHERE o.id = org AND o.state = 'deleting') THEN
            RETURN NULL;
        END IF;
    END IF;
    seen := coalesce(current_setting('launchway.unit_unrecorded', true), '');
    IF strpos(',' || seen || ',', ',' || TG_ARGV[0] || ',') = 0 THEN
        PERFORM set_config('launchway.unit_unrecorded', ltrim(seen || ',' || TG_ARGV[0], ','), true);
    END IF;
    RETURN NULL;
END
$written$;

CREATE FUNCTION kernel.unit_recorded() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $recorded$
BEGIN
    IF EXISTS (SELECT FROM recorded r WHERE r.topic <> 'api.call') THEN
        PERFORM set_config('launchway.unit_recorded', 'on', true);
    END IF;
    RETURN NULL;
END
$recorded$;

CREATE TRIGGER unit_recorded AFTER INSERT ON kernel.record_entries REFERENCING NEW TABLE AS recorded
    FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_recorded();

CREATE FUNCTION kernel.unit_commit() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $commit$
DECLARE
    unrecorded text := coalesce(current_setting('launchway.unit_unrecorded', true), '');
BEGIN
    IF unrecorded <> '' AND coalesce(current_setting('launchway.unit_recorded', true), '') = '' THEN
        RAISE EXCEPTION 'the transaction changed data and recorded nothing'
            USING ERRCODE = 'LWU01', DETAIL = unrecorded;
    END IF;
    RETURN NULL;
END
$commit$;

-- The wall walls, marks and checks: row-level security enabled and forced, the one policy, the four triggers of the mark (which
-- name the table's root) and, on a table that holds rows, the deferred check.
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
    IF (SELECT c.relkind FROM pg_class c WHERE c.oid = rel) = 'r' THEN
        EXECUTE format('DROP TRIGGER IF EXISTS unit_commit ON %s', rel);
        EXECUTE format('CREATE CONSTRAINT TRIGGER unit_commit AFTER INSERT OR UPDATE OR DELETE ON %s '
            'DEFERRABLE INITIALLY DEFERRED FOR EACH ROW '
            'WHEN (coalesce(current_setting(''launchway.unit_queued'', true), '''') <> set_config(''launchway.unit_queued'', ''on'', true)) '
            'EXECUTE FUNCTION kernel.unit_commit()', rel);
    END IF;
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
