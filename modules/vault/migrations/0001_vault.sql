-- The entries of an Organization's vault: a name, where the value is kept (a kind of store, the store's name on a Station, a key and
-- optionally a field) and what it is for. An entry holds no value and no ciphertext: the value stays in the store, which the Station of
-- the Organization reads. A pipeline names an entry; the platform checks the rules and answers with the reference.
-- The table follows every convention of a module's table: org_id first, the key is (org_id, id), and the wall is put on it in the file
-- that makes it.
CREATE TABLE vault.entries (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    use text NOT NULL,
    store_kind text NOT NULL,
    store_name text NOT NULL,
    key text NOT NULL,
    field text NOT NULL DEFAULT '',
    description text NOT NULL DEFAULT '',
    created_by_kind text NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT entries_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT entries_name_key UNIQUE (org_id, name),
    CONSTRAINT entries_name_check CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    CONSTRAINT entries_use_check CHECK (use IN ('env', 'git', 'registry')),
    CONSTRAINT entries_store_kind_check CHECK (store_kind IN ('vault', 'kubernetes')),
    CONSTRAINT entries_store_name_check CHECK (store_name ~ '^[a-z][a-z0-9_-]{0,62}$'),
    CONSTRAINT entries_key_check CHECK (length(key) BETWEEN 1 AND 200),
    CONSTRAINT entries_field_check CHECK (length(field) <= 100),
    CONSTRAINT entries_description_check CHECK (length(description) <= 500),
    CONSTRAINT entries_created_by_kind_check CHECK (created_by_kind IN ('person', 'service', 'agent', 'operator'))
);

SELECT kernel.wall('vault.entries');

COMMENT ON TABLE vault.entries IS 'class=operational; about=the named secrets of an Organization: where each value is kept and what it is for, never the value';
COMMENT ON COLUMN vault.entries.org_id IS 'class=operational';
COMMENT ON COLUMN vault.entries.id IS 'class=operational';
COMMENT ON COLUMN vault.entries.name IS 'class=operational; note=the name a pipeline writes to use the entry, unique in the Organization';
COMMENT ON COLUMN vault.entries.use IS 'class=operational; note=env for a variable of a step, git for a Git credential, registry for a registry credential';
COMMENT ON COLUMN vault.entries.store_kind IS 'class=operational; note=the kind of store the value is kept in: vault or kubernetes, read on a Station';
COMMENT ON COLUMN vault.entries.store_name IS 'class=operational; note=the name of the store in the store file of the Stations';
COMMENT ON COLUMN vault.entries.key IS 'class=operational; note=the key of the secret in its store, never the value';
COMMENT ON COLUMN vault.entries.field IS 'class=operational; note=the field of the key, empty when the store holds one value under it';
COMMENT ON COLUMN vault.entries.description IS 'class=operational; note=what the entry is for, in words a person wrote, never a value';
COMMENT ON COLUMN vault.entries.created_by_kind IS 'class=operational; note=the kind of the principal that made the entry';
COMMENT ON COLUMN vault.entries.created_by IS 'class=operational; note=the id of the principal that made the entry';
COMMENT ON COLUMN vault.entries.created_at IS 'class=operational';
COMMENT ON COLUMN vault.entries.updated_at IS 'class=operational';
