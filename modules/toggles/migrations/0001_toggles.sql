-- The toggles of an Organization and their state in each environment. A toggle belongs to a Project of the Organization and is a definition
-- (a key that is unique in the Project, a type, a kind, a salt that fixes its percentage buckets and, for a kill switch, its safe value);
-- its state in an environment (on or off, rules, prerequisites and what it serves otherwise) is the document the evaluator package reads,
-- kept in the clear as it was checked (a module cannot hold a sealed column yet), though its rules hold the values of clauses that may name
-- people (an email, a user id): personal data. A state belongs to an environment by the
-- environment's id, which the delivery module answers: a name can be given again to another environment, an id never is, so a state is never inherited by an environment that only has the name of the one it was set for. The name is kept beside the
-- id only to be shown. The Organization's limit on toggles is counted under a lock row, so creations that race cannot pass it. Every table
-- follows the conventions of a module's table: org_id first, the key starts with it, and the wall is put on each in the file that makes it.
CREATE TABLE toggles.toggles (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    project_id uuid NOT NULL,
    key text NOT NULL,
    description text NOT NULL DEFAULT '',
    value_type text NOT NULL,
    kind text NOT NULL,
    salt text NOT NULL,
    safe_value jsonb,
    is_archived boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1,
    created_by_kind text NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT toggles_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT toggles_project_id_key_key UNIQUE (org_id, project_id, key),
    CONSTRAINT toggles_key_check CHECK (key ~ '^[a-z][a-z0-9._-]{0,63}$'),
    CONSTRAINT toggles_description_check CHECK (length(description) <= 1024),
    CONSTRAINT toggles_value_type_check CHECK (value_type IN ('boolean', 'string', 'number', 'json')),
    CONSTRAINT toggles_kind_check CHECK (kind IN ('release', 'kill', 'experiment', 'operational', 'permission')),
    CONSTRAINT toggles_salt_check CHECK (length(salt) BETWEEN 1 AND 128),
    CONSTRAINT toggles_version_check CHECK (version > 0),
    CONSTRAINT toggles_created_by_kind_check CHECK (created_by_kind IN ('person', 'service', 'agent', 'operator'))
);

-- The Organization-wide list pages in the order of the key, then the Project.
CREATE INDEX toggles_org_id_key_project_id_idx ON toggles.toggles (org_id, key, project_id);

SELECT kernel.wall('toggles.toggles');

COMMENT ON TABLE toggles.toggles IS 'class=operational; about=the feature toggles of an Organization: key, type, kind, salt and the safe value of a kill switch';
COMMENT ON COLUMN toggles.toggles.org_id IS 'class=operational';
COMMENT ON COLUMN toggles.toggles.id IS 'class=operational';
COMMENT ON COLUMN toggles.toggles.project_id IS 'class=operational; note=the Project of the Organization the toggle belongs to, which the kernel keeps, and in which the key is unique';
COMMENT ON COLUMN toggles.toggles.key IS 'class=operational; note=the key an application asks for, unique in the Project';
COMMENT ON COLUMN toggles.toggles.description IS 'class=operational; note=what the toggle is for, in words a person wrote';
COMMENT ON COLUMN toggles.toggles.value_type IS 'class=operational; note=boolean, string, number or json';
COMMENT ON COLUMN toggles.toggles.kind IS 'class=operational; note=release, kill, experiment, operational or permission';
COMMENT ON COLUMN toggles.toggles.salt IS 'class=operational; note=the text that fixes the buckets of a percentage rollout, never changed once made';
COMMENT ON COLUMN toggles.toggles.safe_value IS 'class=operational; note=the value of a kill switch that stops the risky thing, empty for another kind';
COMMENT ON COLUMN toggles.toggles.is_archived IS 'class=operational; note=an archived toggle is not served and takes no change of state';
COMMENT ON COLUMN toggles.toggles.version IS 'class=operational; note=counts the changes of the definition, for the ETag';
COMMENT ON COLUMN toggles.toggles.created_by_kind IS 'class=operational; note=the kind of the principal that made the toggle';
COMMENT ON COLUMN toggles.toggles.created_by IS 'class=operational; note=the id of the principal that made the toggle';
COMMENT ON COLUMN toggles.toggles.created_at IS 'class=operational';
COMMENT ON COLUMN toggles.toggles.updated_at IS 'class=operational';

-- A state belongs to a toggle of the same Organization; the module removes the states of a toggle with it, in the same transaction, so the
-- table holds no foreign key. is_enabled and prerequisite_keys are copies of two facts the body holds, kept so that the
-- module can ask which toggles are on and which are named as a prerequisite without reading every body.
CREATE TABLE toggles.states (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    toggle_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    environment text NOT NULL,
    is_enabled boolean NOT NULL,
    prerequisite_keys text[] NOT NULL DEFAULT '{}',
    body jsonb NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    changed_by_kind text NOT NULL,
    changed_by uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT states_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT states_toggle_id_environment_id_key UNIQUE (org_id, toggle_id, environment_id),
    CONSTRAINT states_environment_check CHECK (length(environment) BETWEEN 1 AND 64),
    CONSTRAINT states_body_check CHECK (jsonb_typeof(body) = 'object'),
    CONSTRAINT states_version_check CHECK (version > 0),
    CONSTRAINT states_changed_by_kind_check CHECK (changed_by_kind IN ('person', 'service', 'agent', 'operator'))
);

-- The check of an archive asks which states of the Organization name any prerequisite: only those rows are in this index.
CREATE INDEX states_org_id_with_prerequisites_idx ON toggles.states (org_id) WHERE prerequisite_keys <> '{}';

SELECT kernel.wall('toggles.states');

COMMENT ON TABLE toggles.states IS 'class=operational; about=the state of a toggle in an environment: on or off, its prerequisites, its rules and what it serves otherwise. It holds personal data in the clear (the values of rules: user ids, email addresses) until a module can hold a sealed column';
COMMENT ON COLUMN toggles.states.org_id IS 'class=operational';
COMMENT ON COLUMN toggles.states.id IS 'class=operational';
COMMENT ON COLUMN toggles.states.toggle_id IS 'class=operational';
COMMENT ON COLUMN toggles.states.environment_id IS 'class=operational; note=the id of the environment, which the delivery module owns: the state belongs to this environment and to no other that may take its name';
COMMENT ON COLUMN toggles.states.environment IS 'class=operational; note=the name the environment had when the state was last changed, kept to be shown in the ledger and the answers';
COMMENT ON COLUMN toggles.states.is_enabled IS 'class=operational; note=whether the state is on, a copy of what the body says';
COMMENT ON COLUMN toggles.states.prerequisite_keys IS 'class=operational; note=the keys of the toggles the state names as prerequisites, a copy of what the body says, at most ten';
COMMENT ON COLUMN toggles.states.body IS 'class=operational; note=the state the evaluator reads, checked against its bounds before it is kept, and the values of its clauses may name a person (an email, a user id), so it is customer content kept in the clear until a module can hold a sealed column';
COMMENT ON COLUMN toggles.states.version IS 'class=operational; note=counts the changes of the state, for the ETag';
COMMENT ON COLUMN toggles.states.changed_by_kind IS 'class=operational; note=the kind of the principal that last changed the state';
COMMENT ON COLUMN toggles.states.changed_by IS 'class=operational; note=the id of the principal that last changed the state';
COMMENT ON COLUMN toggles.states.updated_at IS 'class=operational';

-- One row for the one kind of thing an Organization holds a limit on (toggles). A creation locks its row before it counts, so two creations
-- at once cannot both take the last place.
CREATE TABLE toggles.quota_locks (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL,
    CONSTRAINT quota_locks_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT quota_locks_kind_check CHECK (kind IN ('toggles'))
);

CREATE UNIQUE INDEX quota_locks_org_id_kind_key ON toggles.quota_locks (org_id, kind);

SELECT kernel.wall('toggles.quota_locks');

COMMENT ON TABLE toggles.quota_locks IS 'class=operational; about=the row a creation locks before it counts against the limit of an Organization';
COMMENT ON COLUMN toggles.quota_locks.org_id IS 'class=operational';
COMMENT ON COLUMN toggles.quota_locks.id IS 'class=operational';
COMMENT ON COLUMN toggles.quota_locks.kind IS 'class=operational';
