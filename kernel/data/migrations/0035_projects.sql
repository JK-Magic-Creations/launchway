-- Projects: the folders an Organization's resources are grouped in, and the register of those resources.
--
-- A Project is a folder: it owns nothing but its place. It has a parent (none for a Project at the top), a name in the grammar of
-- a slug, and a path, the names from the top joined by '/'. The path is kept as the bytes of its text, so a range of paths is the
-- order of bytes whatever the database's collation: everything below a Project is the range [path || '/', path || '0'), one
-- index scan. ancestors is the ids from the top Project down to the Project itself, so a check of a right asks one question per
-- ancestor (bounded by the depth) and never walks a tree. A move rewrites the path and the ancestors of the Project and of every
-- Project below it, in one statement, and of nothing else: resources name their Project, not its path.
--
-- Every Organization has one default Project (is_default), whose id is derived from the Organization's id, so it can be named
-- before the first write that needs it makes it. The path and the name are addresses, as an Organization's slug is: they are kept
-- in the clear and shown in listings; a display name, which would be the customer's own words, is not kept here.
CREATE TABLE kernel.projects (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    parent_id uuid,
    name text NOT NULL,
    path bytea NOT NULL,
    ancestors uuid[] NOT NULL,
    depth int2 NOT NULL,
    is_default boolean NOT NULL DEFAULT false,
    state text NOT NULL DEFAULT 'active',
    version int8 NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT projects_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT projects_org_id_path_key UNIQUE (org_id, path),
    CONSTRAINT projects_parent_id_fkey FOREIGN KEY (org_id, parent_id) REFERENCES kernel.projects (org_id, id),
    CONSTRAINT projects_name_check CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    CONSTRAINT projects_path_check CHECK (octet_length(path) BETWEEN 1 AND 4096),
    CONSTRAINT projects_depth_check CHECK (depth BETWEEN 1 AND 64),
    CONSTRAINT projects_state_check CHECK (state IN ('active', 'archived')),
    CONSTRAINT projects_archived_at_check CHECK ((state = 'archived') = (archived_at IS NOT NULL)),
    CONSTRAINT projects_version_check CHECK (version >= 1),
    CONSTRAINT projects_default_check CHECK (NOT is_default OR (parent_id IS NULL AND state = 'active'))
);

-- The children of a Project, in the order of their paths; the top Projects are those whose parent is null.
CREATE INDEX projects_org_id_parent_id_path_idx ON kernel.projects (org_id, parent_id, path);

-- At most one default Project in an Organization.
CREATE UNIQUE INDEX projects_org_id_default_key ON kernel.projects (org_id) WHERE is_default;

SELECT kernel.wall('kernel.projects');

COMMENT ON TABLE kernel.projects IS 'class=operational; about=the folders of an Organization: where each is, by id and by path, and whether it is archived';
COMMENT ON COLUMN kernel.projects.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.projects.id IS 'class=operational';
COMMENT ON COLUMN kernel.projects.parent_id IS 'class=operational';
COMMENT ON COLUMN kernel.projects.name IS 'class=operational; note=an address in the grammar of a slug, shown in listings as the slug of an Organization is: not a display name';
COMMENT ON COLUMN kernel.projects.path IS 'class=operational; note=the names from the top joined by a slash, as the bytes of the text, so a range is the order of bytes';
COMMENT ON COLUMN kernel.projects.ancestors IS 'class=operational; note=the ids from the top Project down to this one';
COMMENT ON COLUMN kernel.projects.depth IS 'class=operational';
COMMENT ON COLUMN kernel.projects.is_default IS 'class=operational';
COMMENT ON COLUMN kernel.projects.state IS 'class=operational';
COMMENT ON COLUMN kernel.projects.version IS 'class=operational';
COMMENT ON COLUMN kernel.projects.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.projects.updated_at IS 'class=operational';
COMMENT ON COLUMN kernel.projects.archived_at IS 'class=operational';

-- An old path of a Project that was renamed or moved: it resolves to the Project until another Project takes the path, which
-- removes the alias in the same transaction. A path below an alias resolves through it (the longest alias that is a prefix).
CREATE TABLE kernel.project_aliases (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    path bytea NOT NULL,
    project_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT project_aliases_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT project_aliases_org_id_path_key UNIQUE (org_id, path),
    CONSTRAINT project_aliases_project_id_fkey FOREIGN KEY (org_id, project_id) REFERENCES kernel.projects (org_id, id) ON DELETE CASCADE,
    CONSTRAINT project_aliases_path_check CHECK (octet_length(path) BETWEEN 1 AND 4096)
);

CREATE INDEX project_aliases_org_id_project_id_idx ON kernel.project_aliases (org_id, project_id);

CREATE INDEX project_aliases_org_id_created_at_idx ON kernel.project_aliases (org_id, created_at, id);

SELECT kernel.wall('kernel.project_aliases');

COMMENT ON TABLE kernel.project_aliases IS 'class=operational; about=the old paths of renamed or moved Projects, which still lead to them';
COMMENT ON COLUMN kernel.project_aliases.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.project_aliases.id IS 'class=operational';
COMMENT ON COLUMN kernel.project_aliases.path IS 'class=operational; note=an old address, as the bytes of its text';
COMMENT ON COLUMN kernel.project_aliases.project_id IS 'class=operational';
COMMENT ON COLUMN kernel.project_aliases.created_at IS 'class=operational';

-- The Organization's own settings of its Projects; no row means the installation's defaults.
CREATE TABLE kernel.project_settings (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    max_depth int2 NOT NULL,
    allow_public boolean NOT NULL DEFAULT false,
    version int8 NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT project_settings_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT project_settings_org_id_key UNIQUE (org_id),
    CONSTRAINT project_settings_max_depth_check CHECK (max_depth BETWEEN 1 AND 64),
    CONSTRAINT project_settings_version_check CHECK (version >= 1)
);

SELECT kernel.wall('kernel.project_settings');

COMMENT ON TABLE kernel.project_settings IS 'class=operational; about=how deep the Organization lets its Projects nest, and whether its resources may be public';
COMMENT ON COLUMN kernel.project_settings.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.project_settings.id IS 'class=operational';
COMMENT ON COLUMN kernel.project_settings.max_depth IS 'class=operational';
COMMENT ON COLUMN kernel.project_settings.allow_public IS 'class=operational; note=whether a resource may be made readable by anyone: when false a public resource is read as visible to the Organization';
COMMENT ON COLUMN kernel.project_settings.version IS 'class=operational';
COMMENT ON COLUMN kernel.project_settings.updated_at IS 'class=operational';

-- The resources of modules that live in a Project: a repository, a pipeline. The kernel knows each by the module's own id and its
-- kind (the module's name, a dot and the kind's name), never by its name or content: the module keeps those. A resource is in
-- exactly one Project, its home, from which it inherits what is granted there. visibility says who may read it beyond its grants.
CREATE TABLE kernel.resources (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    project_id uuid NOT NULL,
    visibility text NOT NULL DEFAULT 'private',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT resources_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT resources_project_id_fkey FOREIGN KEY (org_id, project_id) REFERENCES kernel.projects (org_id, id),
    CONSTRAINT resources_kind_name_check CHECK (kind_name ~ '^[a-z][a-z0-9]{1,30}\.[a-z][a-z0-9_]{0,39}$'),
    CONSTRAINT resources_visibility_check CHECK (visibility IN ('private', 'organization', 'public'))
);

-- The resources of a Project, by kind and id: the list of a Project, and whether a Project holds anything.
CREATE INDEX resources_org_id_project_id_kind_name_id_idx ON kernel.resources (org_id, project_id, kind_name, id);

SELECT kernel.wall('kernel.resources');

COMMENT ON TABLE kernel.resources IS 'class=operational; about=which Project each resource of a module lives in, and who may read it beyond its grants';
COMMENT ON COLUMN kernel.resources.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.resources.id IS 'class=operational; note=the id the module gives the resource';
COMMENT ON COLUMN kernel.resources.kind_name IS 'class=operational';
COMMENT ON COLUMN kernel.resources.project_id IS 'class=operational';
COMMENT ON COLUMN kernel.resources.visibility IS 'class=operational';
COMMENT ON COLUMN kernel.resources.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.resources.updated_at IS 'class=operational';
