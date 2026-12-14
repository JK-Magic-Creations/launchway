-- The Git servers of an Organization: the servers that hold the data of its repositories and serve clone and push. Every
-- repository names one. The platform runs one for every Organization (run_by 'platform'), made with its first repository and
-- marked as the default, so a person who starts out chooses nothing; a customer may register its own (run_by 'customer'),
-- which waits (state 'pending') until it connects and is ready. A name is unique in the Organization by its key, the name in
-- lower case as bytes.
CREATE TABLE git.servers (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    run_by text NOT NULL,
    state text NOT NULL,
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT servers_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT servers_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT servers_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 100),
    CONSTRAINT servers_run_by_check CHECK (run_by IN ('platform', 'customer')),
    CONSTRAINT servers_state_check CHECK (state IN ('pending', 'ready'))
);

-- One name per Git server of an Organization, in any case; the list reads the primary key in the order of the ids.
CREATE UNIQUE INDEX servers_org_id_name_key_key ON git.servers (org_id, name_key);
-- One default Git server per Organization.
CREATE UNIQUE INDEX servers_org_id_key ON git.servers (org_id) WHERE is_default;

SELECT kernel.wall('git.servers');

COMMENT ON TABLE git.servers IS 'class=operational; about=the Git servers that hold the data of the repositories of an Organization';
COMMENT ON COLUMN git.servers.org_id IS 'class=operational';
COMMENT ON COLUMN git.servers.id IS 'class=operational';
COMMENT ON COLUMN git.servers.name IS 'class=operational; note=a name an administrator gives, letters, digits, dot, dash and underscore';
COMMENT ON COLUMN git.servers.name_key IS 'class=operational; note=the name in lower case, as bytes';
COMMENT ON COLUMN git.servers.run_by IS 'class=operational; note=who runs the Git server: the platform or the customer';
COMMENT ON COLUMN git.servers.state IS 'class=operational';
COMMENT ON COLUMN git.servers.is_default IS 'class=operational; note=the Git server of a repository that names none';
COMMENT ON COLUMN git.servers.created_at IS 'class=operational';
COMMENT ON COLUMN git.servers.updated_at IS 'class=operational';

-- The repositories of an Organization. A repository is found by its name, which is the last segment of its address
-- (/{organization}/{repository}.git), and is unique among the live repositories of its Organization by its key: the name in lower
-- case, kept as bytes so the order and the bounds of a prefix are the same whatever the database's collation. A deleted
-- repository stays as a row in the trash (state 'trashed') until it is restored or purged; it holds no name while it is there.
-- The version counts every change of the row, for the ETag of the API and for compare-and-swap. The Git server holds the
-- repository's data; it is chosen when the repository is made.
CREATE TABLE git.repositories (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    visibility text NOT NULL,
    default_branch text NOT NULL,
    is_archived boolean NOT NULL DEFAULT false,
    git_server_id uuid NOT NULL,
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
    CONSTRAINT repositories_git_server_id_fkey FOREIGN KEY (org_id, git_server_id) REFERENCES git.servers (org_id, id),
    CONSTRAINT repositories_state_check CHECK (state IN ('live', 'trashed')),
    CONSTRAINT repositories_trashed_at_check CHECK ((state = 'trashed') = (trashed_at IS NOT NULL)),
    CONSTRAINT repositories_version_check CHECK (version > 0)
);

-- One live repository per name of an Organization; the list and the search by prefix read this index in name order.
CREATE UNIQUE INDEX repositories_org_id_name_key_key ON git.repositories (org_id, name_key) WHERE state = 'live';
-- The repositories a Git server holds.
CREATE INDEX repositories_org_id_git_server_id_idx ON git.repositories (org_id, git_server_id);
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
COMMENT ON COLUMN git.repositories.git_server_id IS 'class=operational; note=the Git server that holds the data of the repository';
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
