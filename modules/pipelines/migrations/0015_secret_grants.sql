-- The grants of secrets: which secret references a pipeline may use, given by an administrator. A grant names a secret reference (a store
-- and a key, which is exact or a prefix that ends in a slash and a star, and optionally one field) and what it is granted to: a hosted
-- repository, which covers the pipelines linked to it, or one pipeline. Nothing is granted by default. A grant holds no secret, only the
-- name of one.
CREATE TABLE pipelines.secret_grants (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    store text NOT NULL,
    key_pattern text NOT NULL,
    field text NOT NULL DEFAULT '',
    use text NOT NULL DEFAULT 'secret',
    target_kind text NOT NULL,
    target_id uuid NOT NULL,
    allow_any_pipeline boolean NOT NULL DEFAULT false,
    definition_paths text[] NOT NULL DEFAULT '{}',
    granted_by_kind text NOT NULL,
    granted_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT secret_grants_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT secret_grants_once_key UNIQUE (org_id, store, key_pattern, field, use, target_kind, target_id),
    CONSTRAINT secret_grants_use_check CHECK (use IN ('secret', 'git')),
    CONSTRAINT secret_grants_store_check CHECK (length(store) BETWEEN 1 AND 100),
    CONSTRAINT secret_grants_key_check CHECK (length(key_pattern) BETWEEN 1 AND 200),
    CONSTRAINT secret_grants_field_check CHECK (length(field) <= 100),
    CONSTRAINT secret_grants_target_check CHECK (target_kind IN ('repository', 'pipeline')),
    CONSTRAINT secret_grants_granted_by_kind_check CHECK (granted_by_kind IN ('person', 'service', 'agent', 'operator'))
);

-- What covers a pipeline: the grants of the pipeline and of the repository it is linked to are read by their targets.
CREATE INDEX secret_grants_org_id_target_idx ON pipelines.secret_grants (org_id, target_kind, target_id);

SELECT kernel.wall('pipelines.secret_grants');

COMMENT ON TABLE pipelines.secret_grants IS 'class=operational; about=the secret references a pipeline may use, as an administrator granted them, each to a repository or a pipeline';
COMMENT ON COLUMN pipelines.secret_grants.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.secret_grants.id IS 'class=operational';
COMMENT ON COLUMN pipelines.secret_grants.store IS 'class=operational; note=the name of the store a secret is kept in, never a value';
COMMENT ON COLUMN pipelines.secret_grants.key_pattern IS 'class=operational; note=the key of the secret in its store, or a prefix that ends in a slash and a star, never a value';
COMMENT ON COLUMN pipelines.secret_grants.field IS 'class=operational; note=the one field of the secret that is granted, empty for any';
COMMENT ON COLUMN pipelines.secret_grants.use IS 'class=operational; note=secret for a secret a step names, git for the credential that clones the repository';
COMMENT ON COLUMN pipelines.secret_grants.allow_any_pipeline IS 'class=operational; note=for a grant to a repository, whether it covers every pipeline linked to it, now and later, which is a choice made out loud';
COMMENT ON COLUMN pipelines.secret_grants.definition_paths IS 'class=operational; note=for a grant to a repository that is not for any pipeline, the definition paths of the pipelines it covers';
COMMENT ON COLUMN pipelines.secret_grants.target_kind IS 'class=operational; note=repository or pipeline';
COMMENT ON COLUMN pipelines.secret_grants.target_id IS 'class=operational; note=the id of the repository or the pipeline the secret is granted to';
COMMENT ON COLUMN pipelines.secret_grants.granted_by_kind IS 'class=operational; note=the kind of the principal that granted it';
COMMENT ON COLUMN pipelines.secret_grants.granted_by IS 'class=operational; note=the id of the principal that granted it';
COMMENT ON COLUMN pipelines.secret_grants.created_at IS 'class=operational';

-- How many grants each Organization holds against its limit, counted on one row that the creation of a grant holds, so two creations at once
-- cannot both take the last place.
CREATE TABLE pipelines.grant_counts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    held bigint NOT NULL,
    CONSTRAINT grant_counts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT grant_counts_held_check CHECK (held >= 0)
);

CREATE UNIQUE INDEX grant_counts_org_id_key ON pipelines.grant_counts (org_id);

SELECT kernel.wall('pipelines.grant_counts');

COMMENT ON TABLE pipelines.grant_counts IS 'class=operational; about=how many grants each Organization holds against its limit';
COMMENT ON COLUMN pipelines.grant_counts.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.grant_counts.id IS 'class=operational';
COMMENT ON COLUMN pipelines.grant_counts.held IS 'class=operational; note=the grants held';
