-- The pipelines of an Organization: where a pipeline's definition is read from and how it is reached. The definition itself is
-- not kept here: it lives in the repository, at the commit a Flight runs. A pipeline is identified by its Organization and its
-- name, which is unique among the live pipelines of the Organization by its key: the name in lower case, kept as bytes so the
-- order and the bounds of a prefix do not depend on the database's collation. The credential reference names where a secret is
-- kept (the store, the key and the field, see kernel/keys); it never holds a value. A deleted pipeline stays in the trash
-- (state 'trashed') until it is restored or purged, and holds no name while it is there. The version counts every change of
-- the row, for the ETag of the API and for compare-and-swap.
CREATE TABLE pipelines.pipelines (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    repository_url text NOT NULL,
    credential_store text,
    credential_key text,
    credential_field text,
    default_branch text NOT NULL,
    definition_path text NOT NULL,
    settings jsonb NOT NULL DEFAULT '{}'::jsonb,
    is_archived boolean NOT NULL DEFAULT false,
    state text NOT NULL DEFAULT 'live',
    version bigint NOT NULL DEFAULT 1,
    trashed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pipelines_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pipelines_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT pipelines_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 100),
    CONSTRAINT pipelines_repository_url_check CHECK (length(repository_url) BETWEEN 1 AND 2048),
    CONSTRAINT pipelines_credential_check CHECK ((credential_store IS NULL) = (credential_key IS NULL)),
    CONSTRAINT pipelines_credential_field_check CHECK (credential_field IS NULL OR credential_store IS NOT NULL),
    CONSTRAINT pipelines_credential_store_check CHECK (credential_store IS NULL OR length(credential_store) BETWEEN 1 AND 100),
    CONSTRAINT pipelines_credential_key_check CHECK (credential_key IS NULL OR length(credential_key) BETWEEN 1 AND 200),
    CONSTRAINT pipelines_credential_field_length_check CHECK (credential_field IS NULL OR length(credential_field) BETWEEN 1 AND 100),
    CONSTRAINT pipelines_default_branch_check CHECK (octet_length(default_branch) BETWEEN 1 AND 200),
    CONSTRAINT pipelines_definition_path_check CHECK (length(definition_path) BETWEEN 1 AND 256),
    CONSTRAINT pipelines_settings_check CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT pipelines_state_check CHECK (state IN ('live', 'trashed')),
    CONSTRAINT pipelines_trashed_at_check CHECK ((state = 'trashed') = (trashed_at IS NOT NULL)),
    CONSTRAINT pipelines_version_check CHECK (version > 0)
);

-- The number of pipelines each Organization holds: its live pipelines, the archived ones and the ones in the trash, until each is removed
-- for good. The quota is read and moved in the transaction that makes or removes a pipeline, on this one row, so two creations at
-- once cannot both take the last place. The trash counts, so a deleted pipeline does not free a place it still holds. One row per
-- Organization that has made a pipeline.
CREATE TABLE pipelines.org_counts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    held bigint NOT NULL,
    CONSTRAINT org_counts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT org_counts_held_check CHECK (held >= 0)
);

-- One count per Organization: the upsert that takes a place reads this index.
CREATE UNIQUE INDEX org_counts_org_id_key ON pipelines.org_counts (org_id);

SELECT kernel.wall('pipelines.org_counts');

COMMENT ON TABLE pipelines.org_counts IS 'class=operational; about=how many pipelines each Organization holds against its limit';
COMMENT ON COLUMN pipelines.org_counts.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.org_counts.id IS 'class=operational';
COMMENT ON COLUMN pipelines.org_counts.held IS 'class=operational; note=the pipelines held, the trash included until each is removed for good';

-- One live pipeline per name of an Organization; the list reads this index in name order.
CREATE UNIQUE INDEX pipelines_org_id_name_key_key ON pipelines.pipelines (org_id, name_key) WHERE state = 'live';
-- The trash of an Organization, in the order of the pipelines' ids.
CREATE INDEX pipelines_org_id_id_idx ON pipelines.pipelines (org_id, id) WHERE state = 'trashed';

SELECT kernel.wall('pipelines.pipelines');

COMMENT ON TABLE pipelines.pipelines IS 'class=operational; about=the pipelines of an Organization: where each one reads its definition from';
COMMENT ON COLUMN pipelines.pipelines.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.id IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.name IS 'class=operational; note=a slug of the Organization: letters, digits, dot, dash and underscore';
COMMENT ON COLUMN pipelines.pipelines.name_key IS 'class=operational; note=the name in lower case, as bytes';
COMMENT ON COLUMN pipelines.pipelines.repository_url IS 'class=operational; note=the address of the repository as given, https or ssh, never rewritten, it holds no credential';
COMMENT ON COLUMN pipelines.pipelines.credential_store IS 'class=operational; note=the store a credential reference names, a reference, never a value';
COMMENT ON COLUMN pipelines.pipelines.credential_key IS 'class=operational; note=the key in the store, a reference, never a value';
COMMENT ON COLUMN pipelines.pipelines.credential_field IS 'class=operational; note=the field of the key, when the store holds several, a reference, never a value';
COMMENT ON COLUMN pipelines.pipelines.default_branch IS 'class=operational; note=a branch name without refs/heads/';
COMMENT ON COLUMN pipelines.pipelines.definition_path IS 'class=operational; note=the path of the definition file in the repository, relative to its root';
COMMENT ON COLUMN pipelines.pipelines.settings IS 'class=operational; note=a JSON object of the pipelines settings';
COMMENT ON COLUMN pipelines.pipelines.is_archived IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.state IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.version IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.trashed_at IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.created_at IS 'class=operational';
COMMENT ON COLUMN pipelines.pipelines.updated_at IS 'class=operational';
