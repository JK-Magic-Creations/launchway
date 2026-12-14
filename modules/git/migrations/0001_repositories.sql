-- The repositories of an Organization. A repository is found by its name, which is the last segment of its address
-- (/{organization}/{repository}.git), and is unique among the live repositories of its Organization by its key: the name in lower
-- case, kept as bytes so the order and the bounds of a prefix are the same whatever the database's collation. A deleted
-- repository stays as a row in the trash (state 'trashed') until it is restored or purged; it holds no name while it is there.
-- The version counts every change of the row, for the ETag of the API and for compare-and-swap. The placement says where the
-- repository's data is kept: on the platform's servers ('server'), or in a store on the customer's side ('customer-side', which
-- names the store); a customer-side placement is a known value that the module refuses as not yet available.
CREATE TABLE git.repositories (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    visibility text NOT NULL,
    default_branch text NOT NULL,
    is_archived boolean NOT NULL DEFAULT false,
    placement text NOT NULL DEFAULT 'server',
    store_id uuid,
    state text NOT NULL DEFAULT 'live',
    version bigint NOT NULL DEFAULT 1,
    trashed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT repositories_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT repositories_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT repositories_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 100),
    CONSTRAINT repositories_visibility_check CHECK (visibility IN ('private', 'internal', 'public')),
    CONSTRAINT repositories_default_branch_check CHECK (octet_length(default_branch) BETWEEN 1 AND 200),
    CONSTRAINT repositories_placement_check CHECK (placement IN ('server', 'customer-side')),
    CONSTRAINT repositories_store_id_check CHECK ((placement = 'customer-side') = (store_id IS NOT NULL)),
    CONSTRAINT repositories_state_check CHECK (state IN ('live', 'trashed')),
    CONSTRAINT repositories_trashed_at_check CHECK ((state = 'trashed') = (trashed_at IS NOT NULL)),
    CONSTRAINT repositories_version_check CHECK (version > 0)
);

-- One live repository per name of an Organization; the list and the search by prefix read this index in name order.
CREATE UNIQUE INDEX repositories_org_id_name_key_key ON git.repositories (org_id, name_key) WHERE state = 'live';
-- The trash of an Organization, in the order of the repositories' ids.
CREATE INDEX repositories_org_id_id_idx ON git.repositories (org_id, id) WHERE state = 'trashed';

SELECT kernel.wall('git.repositories');

COMMENT ON TABLE git.repositories IS 'class=operational; about=the repositories of an Organization that the platform hosts';
COMMENT ON COLUMN git.repositories.org_id IS 'class=operational';
COMMENT ON COLUMN git.repositories.id IS 'class=operational';
COMMENT ON COLUMN git.repositories.name IS 'class=operational; note=an address, like the slug of an Organization: the last segment of the clone address, letters, digits, dot, dash and underscore';
COMMENT ON COLUMN git.repositories.name_key IS 'class=operational; note=the name in lower case, as bytes';
COMMENT ON COLUMN git.repositories.visibility IS 'class=operational';
COMMENT ON COLUMN git.repositories.default_branch IS 'class=operational; note=a branch name without refs/heads/';
COMMENT ON COLUMN git.repositories.is_archived IS 'class=operational';
COMMENT ON COLUMN git.repositories.placement IS 'class=operational; note=where the data of the repository is kept';
COMMENT ON COLUMN git.repositories.store_id IS 'class=operational; note=the customer-side store that keeps the data, for a customer-side placement';
COMMENT ON COLUMN git.repositories.state IS 'class=operational';
COMMENT ON COLUMN git.repositories.version IS 'class=operational';
COMMENT ON COLUMN git.repositories.trashed_at IS 'class=operational';
COMMENT ON COLUMN git.repositories.created_at IS 'class=operational';
COMMENT ON COLUMN git.repositories.updated_at IS 'class=operational';

-- The old addresses of repositories: after a rename, the old name keeps leading to the repository until another repository
-- takes it (which deletes the row). A repository in the trash does not answer at its old names; its rows go with it when it
-- is purged.
CREATE TABLE git.aliases (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    name_key bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT aliases_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT aliases_repository_id_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT aliases_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 100)
);

CREATE UNIQUE INDEX aliases_org_id_name_key_key ON git.aliases (org_id, name_key);
CREATE INDEX aliases_org_id_repository_id_idx ON git.aliases (org_id, repository_id);

SELECT kernel.wall('git.aliases');

COMMENT ON TABLE git.aliases IS 'class=operational; about=the old names that still lead to a renamed repository';
COMMENT ON COLUMN git.aliases.org_id IS 'class=operational';
COMMENT ON COLUMN git.aliases.id IS 'class=operational';
COMMENT ON COLUMN git.aliases.repository_id IS 'class=operational';
COMMENT ON COLUMN git.aliases.name_key IS 'class=operational; note=an old name of the repository in lower case, as bytes';
COMMENT ON COLUMN git.aliases.created_at IS 'class=operational';
