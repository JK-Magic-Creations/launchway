-- Variables: a named value a run may read, set on the Organization or on a Project, for every environment or for one. They are
-- configuration, never secrets: every member who sees the level reads them, and a value shaped like a credential is refused.
CREATE TABLE kernel.variables (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    project_id uuid,
    name text NOT NULL,
    environment text NOT NULL DEFAULT '',
    type_name text NOT NULL,
    value text NOT NULL,
    description text NOT NULL DEFAULT '',
    is_trusted_only boolean NOT NULL DEFAULT false,
    is_locked boolean NOT NULL DEFAULT false,
    version int8 NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT variables_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT variables_project_id_fkey FOREIGN KEY (org_id, project_id) REFERENCES kernel.projects (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT variables_name_check CHECK (name ~ '^[A-Za-z_][A-Za-z0-9_.-]{0,63}$' AND upper(name) NOT LIKE 'LAUNCHWAY\_%'),
    CONSTRAINT variables_environment_check CHECK (octet_length(environment) <= 63),
    CONSTRAINT variables_type_check CHECK (type_name IN ('string', 'number', 'boolean')),
    CONSTRAINT variables_value_check CHECK (octet_length(value) <= 4096),
    CONSTRAINT variables_description_check CHECK (octet_length(description) <= 500),
    CONSTRAINT variables_locked_check CHECK (NOT is_locked OR project_id IS NULL),
    CONSTRAINT variables_version_check CHECK (version >= 1)
);

-- One value for a name and an environment at each level: the Organization's rows have no Project.
CREATE UNIQUE INDEX variables_org_id_name_environment_key ON kernel.variables (org_id, name, environment) WHERE project_id IS NULL;
CREATE UNIQUE INDEX variables_org_id_project_id_name_environment_key ON kernel.variables (org_id, project_id, name, environment) WHERE project_id IS NOT NULL;

-- A Project's variables, for its deletion.
CREATE INDEX variables_org_id_project_id_idx ON kernel.variables (org_id, project_id);

SELECT kernel.wall('kernel.variables');

COMMENT ON TABLE kernel.variables IS 'class=operational; about=the values runs read by name, set on an Organization or a Project';
COMMENT ON COLUMN kernel.variables.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.variables.id IS 'class=operational';
COMMENT ON COLUMN kernel.variables.project_id IS 'class=operational';
COMMENT ON COLUMN kernel.variables.name IS 'class=operational';
COMMENT ON COLUMN kernel.variables.environment IS 'class=operational';
COMMENT ON COLUMN kernel.variables.type_name IS 'class=operational';
COMMENT ON COLUMN kernel.variables.value IS 'class=operational; note=configuration that every member of the level reads: never a secret, and a value shaped like a credential is refused';
COMMENT ON COLUMN kernel.variables.description IS 'class=operational';
COMMENT ON COLUMN kernel.variables.is_trusted_only IS 'class=operational';
COMMENT ON COLUMN kernel.variables.is_locked IS 'class=operational';
COMMENT ON COLUMN kernel.variables.version IS 'class=operational';
COMMENT ON COLUMN kernel.variables.updated_at IS 'class=operational';

-- What each variable was, one row for each change, kept after the variable is deleted. Who made the change is in the records.
CREATE TABLE kernel.variable_changes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    project_id uuid,
    name text NOT NULL,
    environment text NOT NULL DEFAULT '',
    action text NOT NULL,
    value text NOT NULL,
    is_locked boolean NOT NULL DEFAULT false,
    changed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT variable_changes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT variable_changes_project_id_fkey FOREIGN KEY (org_id, project_id) REFERENCES kernel.projects (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT variable_changes_action_check CHECK (action IN ('set', 'deleted', 'locked', 'unlocked'))
);

CREATE INDEX variable_changes_org_id_project_id_name_id_idx ON kernel.variable_changes (org_id, project_id, name, id);

SELECT kernel.wall('kernel.variable_changes');

COMMENT ON TABLE kernel.variable_changes IS 'class=operational; about=the earlier values of variables, for the history of one';
COMMENT ON COLUMN kernel.variable_changes.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.id IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.project_id IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.name IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.environment IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.action IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.value IS 'class=operational; note=a variable value, never a secret';
COMMENT ON COLUMN kernel.variable_changes.is_locked IS 'class=operational';
COMMENT ON COLUMN kernel.variable_changes.changed_at IS 'class=operational';
