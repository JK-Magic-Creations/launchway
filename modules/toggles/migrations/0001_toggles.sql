-- The toggles of an Organization and their state in each environment. A toggle is a definition (a key, a type, a kind, a salt that fixes
-- its percentage buckets and, for a kill switch, its safe value); its state in an environment (on or off, rules, prerequisites and what
-- it serves otherwise) is the document the evaluator package reads, kept as it was checked. An environment is named by the text that the
-- delivery module answers for it, in its own case; the module keeps no copy of the environment. Both tables follow the conventions of a
-- module's table: org_id first, the key starts with it, and the wall is put on each in the file that makes it.
CREATE TABLE toggles.toggles (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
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
    CONSTRAINT toggles_key_key UNIQUE (org_id, key),
    CONSTRAINT toggles_key_check CHECK (key ~ '^[a-z][a-z0-9._-]{0,63}$'),
    CONSTRAINT toggles_description_check CHECK (length(description) <= 1024),
    CONSTRAINT toggles_value_type_check CHECK (value_type IN ('boolean', 'string', 'number', 'json')),
    CONSTRAINT toggles_kind_check CHECK (kind IN ('release', 'kill', 'experiment', 'operational', 'permission')),
    CONSTRAINT toggles_salt_check CHECK (length(salt) BETWEEN 1 AND 128),
    CONSTRAINT toggles_version_check CHECK (version > 0),
    CONSTRAINT toggles_created_by_kind_check CHECK (created_by_kind IN ('person', 'service', 'agent', 'operator'))
);

SELECT kernel.wall('toggles.toggles');

COMMENT ON TABLE toggles.toggles IS 'class=operational; about=the feature toggles of an Organization: key, type, kind, salt and the safe value of a kill switch';
COMMENT ON COLUMN toggles.toggles.org_id IS 'class=operational';
COMMENT ON COLUMN toggles.toggles.id IS 'class=operational';
COMMENT ON COLUMN toggles.toggles.key IS 'class=operational; note=the key an application asks for, unique in the Organization';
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
-- table holds no foreign key.
CREATE TABLE toggles.states (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    toggle_id uuid NOT NULL,
    environment text NOT NULL,
    body jsonb NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    changed_by_kind text NOT NULL,
    changed_by uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT states_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT states_toggle_id_environment_key UNIQUE (org_id, toggle_id, environment),
    CONSTRAINT states_environment_check CHECK (length(environment) BETWEEN 1 AND 64),
    CONSTRAINT states_body_check CHECK (jsonb_typeof(body) = 'object'),
    CONSTRAINT states_version_check CHECK (version > 0),
    CONSTRAINT states_changed_by_kind_check CHECK (changed_by_kind IN ('person', 'service', 'agent', 'operator'))
);

SELECT kernel.wall('toggles.states');

COMMENT ON TABLE toggles.states IS 'class=operational; about=the state of a toggle in an environment: on or off, its prerequisites, its rules and what it serves otherwise';
COMMENT ON COLUMN toggles.states.org_id IS 'class=operational';
COMMENT ON COLUMN toggles.states.id IS 'class=operational';
COMMENT ON COLUMN toggles.states.toggle_id IS 'class=operational';
COMMENT ON COLUMN toggles.states.environment IS 'class=operational; note=the name of the environment as the delivery module gives it';
COMMENT ON COLUMN toggles.states.body IS 'class=operational; note=the state the evaluator reads, checked against its bounds before it is kept, and the values in it name no person';
COMMENT ON COLUMN toggles.states.version IS 'class=operational; note=counts the changes of the state, for the ETag';
COMMENT ON COLUMN toggles.states.changed_by_kind IS 'class=operational; note=the kind of the principal that last changed the state';
COMMENT ON COLUMN toggles.states.changed_by IS 'class=operational; note=the id of the principal that last changed the state';
COMMENT ON COLUMN toggles.states.updated_at IS 'class=operational';
