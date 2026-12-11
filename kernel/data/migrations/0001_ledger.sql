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
