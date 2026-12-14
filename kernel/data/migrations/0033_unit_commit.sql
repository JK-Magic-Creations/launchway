-- The check of a unit at its commit. A unit's transaction that wrote a row of a table behind the wall that is not bookkeeping,
-- and wrote no entry of the ledger, does not commit: the database refuses it. Four marks, each a transaction-local setting that
-- only these functions set (the migration check refuses a query that names one, and a module sends no SQL of its own):
--
-- * the mark of the writes (launchway.unit_written): every table behind the wall a statement wrote, as before;
-- * the mark of the unrecorded writes (launchway.unit_unrecorded): in a transaction bound to an Organization, the tables written
--   that need an entry. The ledger itself needs none (its rows are the record), a table the binding
--   names as bookkeeping (launchway.unit_kept) needs none, and neither does a delete while the bound Organization is being
--   deleted (its erasure). Only a binding that says the transaction is a unit of work's (launchway.unit = 'on') is checked: the
--   kernel's own work records what it records itself, and a unit of work begins only on a transaction bound so;
-- * the mark of the record (launchway.unit_recorded): set when a statement writes an entry of the ledger that is not the entry
--   that ends a call (api.call) nor the entry of a recorded read (api.read): neither is the record of a write, so neither clears
--   the check of a row the transaction wrote;
-- * the mark of the queued check (launchway.unit_queued): 'on' while a check is queued and has not run.
--
-- The check: every table behind the wall that holds rows carries a deferred constraint trigger (kernel.unit_commit). Its WHEN
-- queues the check for a row only when no check is queued (it compares the queued mark with its new value as it sets it), so a
-- transaction that writes queues one check, run at COMMIT, and pays nothing more for each further row. The check clears the queued
-- mark when it runs, so a row written after it queues a new one.
--
-- Why no write can escape it, whatever runs the check early (SET CONSTRAINTS ... IMMEDIATE, all or by name, deferred again or not)
-- and in whatever order the row's check and the statement's mark run: a write that needs an entry is seen by a check that runs
-- after it. When the statement trigger marks its table, either a check is queued and has not run (the queued mark is 'on'), and it
-- runs later, by COMMIT at the latest, and reads the mark; or none is (the mark is empty: a check queued by this statement's own
-- rows already ran, before this trigger), and the statement trigger refuses at once unless the transaction has recorded. A check
-- that runs before the statement trigger also counts its own row's table, so the check alone refuses such a write too. A save
-- point rolled back takes its marks and its queued or run checks with it alike (the database fires a rolled-back check again). A
-- truncation (which only the owner may run) queues no check, and is refused at once in a unit's transaction.
CREATE OR REPLACE FUNCTION kernel.unit_written() RETURNS trigger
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
    seen := coalesce(pg_catalog.current_setting('launchway.unit_written', true), '');
    IF pg_catalog.strpos(',' || seen || ',', ',' || TG_ARGV[0] || ',') = 0 THEN
        PERFORM pg_catalog.set_config('launchway.unit_written', pg_catalog.ltrim(seen || ',' || TG_ARGV[0], ','), true);
    END IF;
    IF nullif(pg_catalog.current_setting('launchway.org', true), '') IS NULL
        OR pg_catalog.current_setting('launchway.unit', true) IS DISTINCT FROM 'on' THEN
        RETURN NULL;
    END IF;
    IF TG_ARGV[0] IN ('kernel.record_entries', 'kernel.record_private')
        OR pg_catalog.strpos(',' || coalesce(pg_catalog.current_setting('launchway.unit_kept', true), '') || ',', ',' || TG_ARGV[0] || ',') > 0 THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        IF EXISTS (SELECT FROM kernel.organizations o
            WHERE o.id = nullif(pg_catalog.current_setting('launchway.org', true), '')::uuid AND o.state = 'deleting') THEN
            RETURN NULL;
        END IF;
    END IF;
    seen := coalesce(pg_catalog.current_setting('launchway.unit_unrecorded', true), '');
    IF pg_catalog.strpos(',' || seen || ',', ',' || TG_ARGV[0] || ',') = 0 THEN
        seen := pg_catalog.ltrim(seen || ',' || TG_ARGV[0], ',');
        PERFORM pg_catalog.set_config('launchway.unit_unrecorded', seen, true);
    END IF;
    IF coalesce(pg_catalog.current_setting('launchway.unit_queued', true), '') = ''
        AND coalesce(pg_catalog.current_setting('launchway.unit_recorded', true), '') = '' THEN
        RAISE EXCEPTION 'the transaction changed data and recorded nothing'
            USING ERRCODE = 'LWU01', DETAIL = seen;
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
    IF EXISTS (SELECT FROM recorded r WHERE r.topic NOT IN ('api.call', 'api.read')) THEN
        PERFORM pg_catalog.set_config('launchway.unit_recorded', 'on', true);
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
    unrecorded text := coalesce(pg_catalog.current_setting('launchway.unit_unrecorded', true), '');
    own boolean;
BEGIN
    PERFORM pg_catalog.set_config('launchway.unit_queued', '', true);
    IF coalesce(pg_catalog.current_setting('launchway.unit_recorded', true), '') <> '' THEN
        RETURN NULL;
    END IF;
    IF nullif(pg_catalog.current_setting('launchway.org', true), '') IS NULL
        OR pg_catalog.current_setting('launchway.unit', true) IS DISTINCT FROM 'on' THEN
        RETURN NULL;
    END IF;
    IF pg_catalog.strpos(',' || unrecorded || ',', ',' || TG_ARGV[0] || ',') = 0
        AND TG_ARGV[0] NOT IN ('kernel.record_entries', 'kernel.record_private')
        AND pg_catalog.strpos(',' || coalesce(pg_catalog.current_setting('launchway.unit_kept', true), '') || ',', ',' || TG_ARGV[0] || ',') = 0 THEN
        own := true;
        IF TG_OP = 'DELETE' THEN
            own := NOT EXISTS (SELECT FROM kernel.organizations o
                WHERE o.id = nullif(pg_catalog.current_setting('launchway.org', true), '')::uuid AND o.state = 'deleting');
        END IF;
        IF own THEN
            unrecorded := pg_catalog.ltrim(unrecorded || ',' || TG_ARGV[0], ',');
        END IF;
    END IF;
    IF unrecorded <> '' THEN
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
    rel regclass := pg_catalog.to_regclass(target);
    root regclass;
BEGIN
    IF rel IS NULL THEN
        RAISE EXCEPTION 'kernel.wall: no table %', target;
    END IF;
    root := coalesce(pg_partition_root(rel), rel);
    EXECUTE pg_catalog.format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', rel);
    EXECUTE pg_catalog.format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', rel);
    IF NOT EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = rel AND p.polname = 'org_wall') THEN
        EXECUTE pg_catalog.format(
            'CREATE POLICY org_wall ON %s AS PERMISSIVE FOR ALL TO PUBLIC '
            'USING (org_id = nullif(current_setting(''launchway.org'', true), '''')::uuid) '
            'WITH CHECK (org_id = nullif(current_setting(''launchway.org'', true), '''')::uuid)', rel);
    END IF;
    EXECUTE pg_catalog.format('CREATE OR REPLACE TRIGGER unit_written_insert AFTER INSERT ON %s REFERENCING NEW TABLE AS written '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    EXECUTE pg_catalog.format('CREATE OR REPLACE TRIGGER unit_written_update AFTER UPDATE ON %s REFERENCING NEW TABLE AS written '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    EXECUTE pg_catalog.format('CREATE OR REPLACE TRIGGER unit_written_delete AFTER DELETE ON %s REFERENCING OLD TABLE AS written '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    EXECUTE pg_catalog.format('CREATE OR REPLACE TRIGGER unit_written_truncate AFTER TRUNCATE ON %s '
        'FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written(%L)', rel, root::text);
    IF (SELECT c.relkind FROM pg_class c WHERE c.oid = rel) = 'r' THEN
        EXECUTE pg_catalog.format('DROP TRIGGER IF EXISTS unit_commit ON %s', rel);
        EXECUTE pg_catalog.format('CREATE CONSTRAINT TRIGGER unit_commit AFTER INSERT OR UPDATE OR DELETE ON %s '
            'DEFERRABLE INITIALLY DEFERRED FOR EACH ROW '
            'WHEN (coalesce(pg_catalog.current_setting(''launchway.unit_queued'', true), '''') <> pg_catalog.set_config(''launchway.unit_queued'', ''on'', true)) '
            'EXECUTE FUNCTION kernel.unit_commit(%L)', rel, root::text);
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
