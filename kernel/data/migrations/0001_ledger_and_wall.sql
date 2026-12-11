-- The migration ledger: one row for every migration that has been applied, by the part of the program that owns it
-- (its source), its number, and a checksum of the file as it was applied. The runner refuses to go on when an applied
-- migration has changed or has gone missing.
--
-- It describes the installation, not an Organization, so it is one of the few global tables. The runner makes the
-- schema (every source owns one schema, named after it, and no migration creates it) and sets the rights on it.
CREATE TABLE kernel.schema_migrations (
    id uuid NOT NULL,
    source text NOT NULL,
    version integer NOT NULL,
    name text NOT NULL,
    checksum text NOT NULL,
    is_transactional boolean NOT NULL,
    applied_at timestamptz NOT NULL DEFAULT now(),
    duration_ms bigint NOT NULL,
    CONSTRAINT schema_migrations_pkey PRIMARY KEY (id),
    CONSTRAINT schema_migrations_source_version_key UNIQUE (source, version),
    CONSTRAINT schema_migrations_source_check CHECK (source ~ '^[a-z][a-z0-9_]{0,39}$'),
    CONSTRAINT schema_migrations_version_check CHECK (version > 0),
    CONSTRAINT schema_migrations_name_check CHECK (name ~ '^[a-z][a-z0-9_]*$'),
    CONSTRAINT schema_migrations_checksum_check CHECK (checksum ~ '^[0-9a-f]{64}$'),
    CONSTRAINT schema_migrations_duration_ms_check CHECK (duration_ms >= 0)
);

-- The wall: the one way a table of an Organization gets its row-level security. A migration of any source calls
--   SELECT kernel.wall('schema.table');
-- and the table is walled: row-level security enabled and forced, and exactly one policy, for every command and every
-- role, that lets a session see and write only the rows of the Organization it has bound. No migration writes a
-- policy of its own (the migration check refuses CREATE POLICY and ALTER TABLE ... ROW LEVEL SECURITY anywhere), and the
-- check compares the policies of every table with this one, to the letter.
CREATE FUNCTION kernel.wall(target text) RETURNS void
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $wall$
DECLARE
    rel regclass := to_regclass(target);
BEGIN
    IF rel IS NULL THEN
        RAISE EXCEPTION 'kernel.wall: no table %', target;
    END IF;
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', rel);
    EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', rel);
    EXECUTE format(
        'CREATE POLICY org_wall ON %s AS PERMISSIVE FOR ALL TO PUBLIC '
        'USING (org_id = nullif(current_setting(''launchway.org'', true), '''')::uuid) '
        'WITH CHECK (org_id = nullif(current_setting(''launchway.org'', true), '''')::uuid)', rel);
END
$wall$;
