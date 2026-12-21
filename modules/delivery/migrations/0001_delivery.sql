-- The delivery records of an Organization: the stages it names, its environments in the order a change is promoted through them, and
-- the freezes on them. An Organization starts with none of these: the four built-in stages (dev, test, staging, production) exist in
-- the code, and an environment is made by a person or by the first thing that names it. A stage is a name the Organization chooses with one
-- fixed meaning, production-like or not, which is what rules key on; an environment names its stage by key. A freeze is kept after it
-- ends or is lifted, so the history of what was frozen when stays in the Organization's records.

-- The stages an Organization defines. A stage of the same key as a built-in one replaces the built-in meaning. The key is the
-- name by which an environment refers to the stage.
CREATE TABLE delivery.stages (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    key text NOT NULL,
    label text NOT NULL,
    is_production_like boolean NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stages_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT stages_key_check CHECK (length(key) BETWEEN 1 AND 40),
    CONSTRAINT stages_label_check CHECK (length(label) BETWEEN 1 AND 80),
    CONSTRAINT stages_version_check CHECK (version > 0)
);

-- One stage of each key in an Organization.
CREATE UNIQUE INDEX stages_org_id_key_key ON delivery.stages (org_id, key);

SELECT kernel.wall('delivery.stages');

COMMENT ON TABLE delivery.stages IS 'class=operational; about=the stages an Organization names, each with whether it is production-like';
COMMENT ON COLUMN delivery.stages.org_id IS 'class=operational';
COMMENT ON COLUMN delivery.stages.id IS 'class=operational';
COMMENT ON COLUMN delivery.stages.key IS 'class=operational; note=lower-case letters, digits, dash and underscore';
COMMENT ON COLUMN delivery.stages.label IS 'class=operational; note=the name shown to people';
COMMENT ON COLUMN delivery.stages.is_production_like IS 'class=operational; note=whether the rules that guard production apply to environments of the stage';
COMMENT ON COLUMN delivery.stages.version IS 'class=operational';
COMMENT ON COLUMN delivery.stages.created_at IS 'class=operational';
COMMENT ON COLUMN delivery.stages.updated_at IS 'class=operational';

-- The environments of an Organization. The name is unique among them in any case, kept as bytes in lower case so order does not depend on the
-- database's collation. place is the position in the order a change is promoted through (low first); the server keeps the places
-- dense. change_mode is null and protection is tier while the environment follows its stage: production-like stages make a change record
-- (the Organization's default says whether it also waits for its Clearance) and are protected; the others do neither. window is the typed
-- window, when launches are allowed. is_stage_guessed says the stage was read from the name and no person has confirmed it.
CREATE TABLE delivery.environments (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    description text NOT NULL DEFAULT '',
    stage text NOT NULL,
    is_stage_guessed boolean NOT NULL DEFAULT false,
    place integer NOT NULL,
    change_mode text,
    protection text NOT NULL DEFAULT 'tier',
    min_approvals integer NOT NULL DEFAULT 1,
    self_approval text NOT NULL DEFAULT 'inherit',
    emergency_rollback text NOT NULL DEFAULT 'inherit',
    window_spec jsonb,
    is_archived boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT environments_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT environments_name_check CHECK (length(name) BETWEEN 1 AND 64),
    CONSTRAINT environments_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 64),
    CONSTRAINT environments_description_check CHECK (length(description) <= 500),
    CONSTRAINT environments_stage_check CHECK (length(stage) BETWEEN 1 AND 40),
    CONSTRAINT environments_place_check CHECK (place >= 0),
    CONSTRAINT environments_protection_check CHECK (protection IN ('tier', 'protected', 'open')),
    CONSTRAINT environments_change_mode_check CHECK (change_mode IS NULL OR change_mode IN ('none', 'record', 'required')),
    CONSTRAINT environments_min_approvals_check CHECK (min_approvals BETWEEN 1 AND 10),
    CONSTRAINT environments_self_approval_check CHECK (self_approval IN ('inherit', 'allow', 'deny')),
    CONSTRAINT environments_emergency_rollback_check CHECK (emergency_rollback IN ('inherit', 'allow', 'require_approval')),
    CONSTRAINT environments_window_check CHECK (window_spec IS NULL OR jsonb_typeof(window_spec) = 'object'),
    CONSTRAINT environments_version_check CHECK (version > 0)
);

-- One environment of a name, in any case. Archived environments keep their name.
CREATE UNIQUE INDEX environments_org_id_name_key_key ON delivery.environments (org_id, name_key);
-- The list, in promotion order.
-- The environments of a stage, which a change of the stage reads.
CREATE INDEX environments_org_id_stage_idx ON delivery.environments (org_id, stage, name_key);

CREATE INDEX environments_org_id_place_idx ON delivery.environments (org_id, place, name_key);

SELECT kernel.wall('delivery.environments');

COMMENT ON TABLE delivery.environments IS 'class=operational; about=the environments of an Organization in promotion order, with their stage, change setting, protection and window';
COMMENT ON COLUMN delivery.environments.org_id IS 'class=operational';
COMMENT ON COLUMN delivery.environments.id IS 'class=operational';
COMMENT ON COLUMN delivery.environments.name IS 'class=operational; note=a slug of the Organization: letters, digits, dot, dash and underscore';
COMMENT ON COLUMN delivery.environments.name_key IS 'class=operational; note=the name in lower case, as bytes';
COMMENT ON COLUMN delivery.environments.description IS 'class=operational';
COMMENT ON COLUMN delivery.environments.stage IS 'class=operational; note=the key of a stage of the Organization or a built-in one';
COMMENT ON COLUMN delivery.environments.is_stage_guessed IS 'class=operational; note=the stage was read from the name and no person has confirmed it';
COMMENT ON COLUMN delivery.environments.place IS 'class=operational; note=the place in the order a change is promoted through';
COMMENT ON COLUMN delivery.environments.change_mode IS 'class=operational; note=none, record or required, and empty follows the stage';
COMMENT ON COLUMN delivery.environments.protection IS 'class=operational; note=the word tier follows the stage of the environment, protected and open say so';
COMMENT ON COLUMN delivery.environments.min_approvals IS 'class=operational; note=the fewest different people who must approve a launch here when it is protected';
COMMENT ON COLUMN delivery.environments.self_approval IS 'class=operational; note=inherit, allow or deny: whether the person who asked may approve their own launch';
COMMENT ON COLUMN delivery.environments.emergency_rollback IS 'class=operational; note=inherit, allow or require_approval';
COMMENT ON COLUMN delivery.environments.window_spec IS 'class=operational; note=when launches are allowed: days, from, to, zone and what happens outside';
COMMENT ON COLUMN delivery.environments.is_archived IS 'class=operational';
COMMENT ON COLUMN delivery.environments.version IS 'class=operational';
COMMENT ON COLUMN delivery.environments.created_at IS 'class=operational';
COMMENT ON COLUMN delivery.environments.updated_at IS 'class=operational';

-- The freezes: dates when no launch to an environment is allowed, or to any environment when environment_id is null. A freeze that is
-- lifted early keeps its row with lifted_at set. A freeze outlives the environment it was on: there is no foreign key, the row keeps the
-- environment's name as it was and the time the environment was removed, so the history of what was frozen when stays whole.
CREATE TABLE delivery.freezes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    environment_id uuid,
    environment_name text NOT NULL DEFAULT '',
    environment_deleted_at timestamptz,
    reason text NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    lifted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT freezes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT freezes_environment_name_check CHECK (length(environment_name) <= 64),
    CONSTRAINT freezes_reason_check CHECK (length(reason) BETWEEN 1 AND 300),
    CONSTRAINT freezes_span_check CHECK (ends_at > starts_at)
);

-- The freezes of one environment, newest end first, and the Organization-wide ones, which have no environment.
CREATE INDEX freezes_org_id_environment_id_idx ON delivery.freezes (org_id, environment_id, ends_at DESC, id);
-- All the freezes of the Organization, newest end first: the page that lists them.
CREATE INDEX freezes_org_id_ends_at_idx ON delivery.freezes (org_id, ends_at DESC, id DESC);

SELECT kernel.wall('delivery.freezes');

COMMENT ON TABLE delivery.freezes IS 'class=operational; about=the periods when no launch is allowed, for one environment or for all of them';
COMMENT ON COLUMN delivery.freezes.org_id IS 'class=operational';
COMMENT ON COLUMN delivery.freezes.id IS 'class=operational';
COMMENT ON COLUMN delivery.freezes.environment_id IS 'class=operational; note=null freezes every environment of the Organization';
COMMENT ON COLUMN delivery.freezes.environment_name IS 'class=operational; note=the name of the environment when the freeze was set and empty for a freeze of every environment';
COMMENT ON COLUMN delivery.freezes.environment_deleted_at IS 'class=operational; note=when the environment was removed for good, empty while it exists, and the freeze holds nothing from then on';
COMMENT ON COLUMN delivery.freezes.reason IS 'class=operational; note=why, in a sentence';
COMMENT ON COLUMN delivery.freezes.starts_at IS 'class=operational';
COMMENT ON COLUMN delivery.freezes.ends_at IS 'class=operational';
COMMENT ON COLUMN delivery.freezes.lifted_at IS 'class=operational; note=when the freeze was lifted before its end, empty otherwise';
COMMENT ON COLUMN delivery.freezes.created_at IS 'class=operational';

-- One row for each kind of thing an Organization holds a limit on (environments, stages, freezes, defaults). A creation locks its row before it
-- counts, so two creations at once cannot both take the last place.
CREATE TABLE delivery.quota_locks (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL,
    CONSTRAINT quota_locks_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT quota_locks_kind_check CHECK (kind IN ('environments', 'stages', 'freezes', 'defaults'))
);

CREATE UNIQUE INDEX quota_locks_org_id_kind_key ON delivery.quota_locks (org_id, kind);

SELECT kernel.wall('delivery.quota_locks');

COMMENT ON TABLE delivery.quota_locks IS 'class=operational; about=the row a creation locks before it counts against the limit of an Organization';
COMMENT ON COLUMN delivery.quota_locks.org_id IS 'class=operational';
COMMENT ON COLUMN delivery.quota_locks.id IS 'class=operational';
COMMENT ON COLUMN delivery.quota_locks.kind IS 'class=operational';

-- What an Organization sets for all its environments at once: the change setting that production-like stages follow. One row at most;
-- an Organization with none has record. The setting an environment names itself wins over it.
CREATE TABLE delivery.defaults (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    change_mode text NOT NULL,
    self_approval text NOT NULL DEFAULT 'deny',
    emergency_rollback text NOT NULL DEFAULT 'allow',
    version bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT defaults_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT defaults_change_mode_check CHECK (change_mode IN ('record', 'required')),
    CONSTRAINT defaults_self_approval_check CHECK (self_approval IN ('allow', 'deny')),
    CONSTRAINT defaults_emergency_rollback_check CHECK (emergency_rollback IN ('allow', 'require_approval')),
    CONSTRAINT defaults_version_check CHECK (version > 0)
);

-- One row for an Organization.
CREATE UNIQUE INDEX defaults_org_id_key ON delivery.defaults (org_id);

SELECT kernel.wall('delivery.defaults');

COMMENT ON TABLE delivery.defaults IS 'class=operational; about=the change setting, self-approval and emergency rollback defaults that every production-like environment of an Organization follows when it names none of its own';
COMMENT ON COLUMN delivery.defaults.org_id IS 'class=operational';
COMMENT ON COLUMN delivery.defaults.id IS 'class=operational';
COMMENT ON COLUMN delivery.defaults.change_mode IS 'class=operational; note=record or required';
COMMENT ON COLUMN delivery.defaults.self_approval IS 'class=operational; note=deny or allow';
COMMENT ON COLUMN delivery.defaults.emergency_rollback IS 'class=operational; note=allow or require_approval';
COMMENT ON COLUMN delivery.defaults.version IS 'class=operational';
COMMENT ON COLUMN delivery.defaults.updated_at IS 'class=operational';
