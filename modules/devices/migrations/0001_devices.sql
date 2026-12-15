-- The devices of an Organization: the phones, tablets, laptops and desktop workstations it manages or only tracks, as assets.
-- A device has one enrollment state (invited, enrolling, enrolled, unenrolled, lost, erased, retired), one ownership
-- (organization, personal or shared) and one control level, which together say what may be managed and seen. The platform and the form are open
-- words, checked by shape here (the module knows the forms, and names no platform: a driver does), so a new one needs no migration.
-- last_reported_at is the latest time any fact of the device was seen, for a view that says "as of" and for the answer "unknown"
-- when a device has not reported within its window. The version counts every change of the row, for the ETag of the API.
CREATE TABLE devices.devices (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    platform text NOT NULL,
    form text NOT NULL,
    ownership text NOT NULL,
    control_level text NOT NULL,
    holder_id uuid,
    site text,
    state text NOT NULL DEFAULT 'invited',
    state_changed_at timestamptz NOT NULL DEFAULT now(),
    last_reported_at timestamptz,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT devices_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT devices_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT devices_platform_check CHECK (platform ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT devices_form_check CHECK (form ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT devices_ownership_check CHECK (ownership IN ('organization', 'personal', 'shared')),
    CONSTRAINT devices_control_level_check CHECK (control_level IN ('agent', 'supervised', 'work-profile', 'inventory-only')),
    -- A work profile is the control level of a person's own device and of nothing else; the agent and the full protocol levels are
    -- for devices the organization owns or shares; facts only fits any.
    CONSTRAINT devices_control_ownership_check CHECK (control_level = 'inventory-only' OR (control_level = 'work-profile') = (ownership = 'personal')),
    CONSTRAINT devices_site_check CHECK (site IS NULL OR length(site) BETWEEN 1 AND 100),
    CONSTRAINT devices_state_check CHECK (state IN ('invited', 'enrolling', 'enrolled', 'unenrolled', 'lost', 'erased', 'retired')),
    CONSTRAINT devices_version_check CHECK (version > 0)
);

-- The devices in one state, in the order of their ids; the list with a state filter reads this index.
CREATE INDEX devices_org_id_state_id_idx ON devices.devices (org_id, state, id);
-- The devices a person holds, in the order of their ids: the question asked when a person leaves.
CREATE INDEX devices_org_id_holder_id_id_idx ON devices.devices (org_id, holder_id, id) WHERE holder_id IS NOT NULL;

SELECT kernel.wall('devices.devices');

COMMENT ON TABLE devices.devices IS 'class=operational; about=the devices of an Organization, as assets with an enrollment state, an ownership and a control level';
COMMENT ON COLUMN devices.devices.org_id IS 'class=operational';
COMMENT ON COLUMN devices.devices.id IS 'class=operational; note=the id of the asset, which never changes and is the id of the device in the software graph';
COMMENT ON COLUMN devices.devices.name IS 'class=operational; note=a label an administrator gives, with no secret and no name of a person in it until the module can seal what it keeps';
COMMENT ON COLUMN devices.devices.platform IS 'class=operational; note=the operating system family, a lower-case word';
COMMENT ON COLUMN devices.devices.form IS 'class=operational; note=phone, tablet, laptop or desktop, a lower-case word';
COMMENT ON COLUMN devices.devices.ownership IS 'class=operational; note=organization, personal or shared';
COMMENT ON COLUMN devices.devices.control_level IS 'class=operational; note=what may be managed and seen: agent, supervised, work-profile or inventory-only';
COMMENT ON COLUMN devices.devices.holder_id IS 'class=operational; note=the id of the member who holds the device, no name';
COMMENT ON COLUMN devices.devices.site IS 'class=operational; note=a label of the place where the device is kept';
COMMENT ON COLUMN devices.devices.state IS 'class=operational; note=the enrollment state';
COMMENT ON COLUMN devices.devices.state_changed_at IS 'class=operational';
COMMENT ON COLUMN devices.devices.last_reported_at IS 'class=operational; note=the latest time a fact of the device was seen, from any source';
COMMENT ON COLUMN devices.devices.version IS 'class=operational';
COMMENT ON COLUMN devices.devices.created_at IS 'class=operational';
COMMENT ON COLUMN devices.devices.updated_at IS 'class=operational';

-- The names the outside world gives a device, several to a device: a serial number, a hardware id, an agent's id. A value is
-- unique in its Organization for its scheme, so a device that enrolls again, or is seen by the agent and by a protocol, is one
-- asset. A scheme is an open lower-case word, so a new vendor's identifier needs no migration; the module holds the schemes it
-- knows how to normalize.
CREATE TABLE devices.device_identifiers (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    device_id uuid NOT NULL,
    scheme text NOT NULL,
    value text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT device_identifiers_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT device_identifiers_device_id_fkey FOREIGN KEY (org_id, device_id) REFERENCES devices.devices (org_id, id) ON DELETE CASCADE,
    CONSTRAINT device_identifiers_scheme_check CHECK (scheme ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT device_identifiers_value_check CHECK (length(value) BETWEEN 1 AND 128)
);

CREATE UNIQUE INDEX device_identifiers_org_id_scheme_value_key ON devices.device_identifiers (org_id, scheme, value);
CREATE INDEX device_identifiers_org_id_device_id_id_idx ON devices.device_identifiers (org_id, device_id, id);

SELECT kernel.wall('devices.device_identifiers');

COMMENT ON TABLE devices.device_identifiers IS 'class=operational; about=the identifiers of a device, unique in the Organization for each scheme';
COMMENT ON COLUMN devices.device_identifiers.org_id IS 'class=operational';
COMMENT ON COLUMN devices.device_identifiers.id IS 'class=operational';
COMMENT ON COLUMN devices.device_identifiers.device_id IS 'class=operational';
COMMENT ON COLUMN devices.device_identifiers.scheme IS 'class=operational; note=serial, hardware-uuid, imei, agent and the like, a lower-case word';
COMMENT ON COLUMN devices.device_identifiers.value IS 'class=operational; note=the identifier as the scheme writes it, normalized by the module, in the clear only until the module can seal what it keeps because a serial number can name its holder';
COMMENT ON COLUMN devices.device_identifiers.created_at IS 'class=operational';

-- What is known about a device, a row for each fact and source: the value, where it came from and the time it was seen. A fact
-- without a time cannot be written. Two sources may disagree, so each keeps its own row; a report older than the row's time
-- changes nothing.
CREATE TABLE devices.device_facts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    device_id uuid NOT NULL,
    name text NOT NULL,
    source text NOT NULL,
    value jsonb NOT NULL,
    seen_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT device_facts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT device_facts_device_id_fkey FOREIGN KEY (org_id, device_id) REFERENCES devices.devices (org_id, id) ON DELETE CASCADE,
    CONSTRAINT device_facts_name_check CHECK (name ~ '^[a-z][a-z0-9_.-]{0,99}$'),
    CONSTRAINT device_facts_source_check CHECK (source ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT device_facts_value_check CHECK (jsonb_typeof(value) <> 'null' AND octet_length(value::text) <= 4096)
);

-- One row for each fact of a device from each source; the facts of a device are read in the order of their names.
CREATE UNIQUE INDEX device_facts_org_id_device_id_name_source_key ON devices.device_facts (org_id, device_id, name, source);

SELECT kernel.wall('devices.device_facts');

COMMENT ON TABLE devices.device_facts IS 'class=operational; about=the facts reported about a device, each with its source and the time it was seen';
COMMENT ON COLUMN devices.device_facts.org_id IS 'class=operational';
COMMENT ON COLUMN devices.device_facts.id IS 'class=operational';
COMMENT ON COLUMN devices.device_facts.device_id IS 'class=operational';
COMMENT ON COLUMN devices.device_facts.name IS 'class=operational; note=a dotted lower-case name such as os.version';
COMMENT ON COLUMN devices.device_facts.source IS 'class=operational; note=who reported the fact: agent, a protocol, manual or import';
COMMENT ON COLUMN devices.device_facts.value IS 'class=operational; note=a JSON value of at most 4096 bytes, and the module refuses the names its control level may not collect';
COMMENT ON COLUMN devices.device_facts.seen_at IS 'class=operational; note=the time the source saw the value, not the time it was recorded';
COMMENT ON COLUMN devices.device_facts.recorded_at IS 'class=operational';

-- The history of a device's enrollment: one row for each change of state, the first when the device is made. The channel says how
-- the device was reached when the change was made (agent, or a protocol), where there is one.
CREATE TABLE devices.enrollment_history (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    device_id uuid NOT NULL,
    from_state text,
    to_state text NOT NULL,
    channel text,
    reason text,
    actor_kind text NOT NULL,
    actor_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT enrollment_history_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT enrollment_history_device_id_fkey FOREIGN KEY (org_id, device_id) REFERENCES devices.devices (org_id, id) ON DELETE CASCADE,
    CONSTRAINT enrollment_history_from_state_check CHECK (from_state IS NULL OR from_state IN ('invited', 'enrolling', 'enrolled', 'unenrolled', 'lost', 'erased', 'retired')),
    CONSTRAINT enrollment_history_to_state_check CHECK (to_state IN ('invited', 'enrolling', 'enrolled', 'unenrolled', 'lost', 'erased', 'retired')),
    CONSTRAINT enrollment_history_channel_check CHECK (channel IS NULL OR channel ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT enrollment_history_reason_check CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 500),
    CONSTRAINT enrollment_history_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor'))
);

-- The history of one device, in the order of the ids, which are time ordered.
CREATE INDEX enrollment_history_org_id_device_id_id_idx ON devices.enrollment_history (org_id, device_id, id);

SELECT kernel.wall('devices.enrollment_history');

COMMENT ON TABLE devices.enrollment_history IS 'class=operational; about=the changes of enrollment state of a device, with who made each';
COMMENT ON COLUMN devices.enrollment_history.org_id IS 'class=operational';
COMMENT ON COLUMN devices.enrollment_history.id IS 'class=operational';
COMMENT ON COLUMN devices.enrollment_history.device_id IS 'class=operational';
COMMENT ON COLUMN devices.enrollment_history.from_state IS 'class=operational; note=empty for the first row of a device';
COMMENT ON COLUMN devices.enrollment_history.to_state IS 'class=operational';
COMMENT ON COLUMN devices.enrollment_history.channel IS 'class=operational; note=agent or the protocol the change came through, where there is one';
COMMENT ON COLUMN devices.enrollment_history.reason IS 'class=operational; note=why, in words, required for a loss and a retirement';
COMMENT ON COLUMN devices.enrollment_history.actor_kind IS 'class=operational; note=the kind of actor that made the change, as the ledger names it';
COMMENT ON COLUMN devices.enrollment_history.actor_id IS 'class=operational; note=the id of the actor';
COMMENT ON COLUMN devices.enrollment_history.created_at IS 'class=operational';

-- A configuration profile: a name for a set of settings, required apps and update rules. What it says is in its versions, which
-- never change; latest_number counts them. A retired profile keeps its versions and takes no new one.
CREATE TABLE devices.profiles (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    description text NOT NULL DEFAULT '',
    platform text NOT NULL DEFAULT 'any',
    state text NOT NULL DEFAULT 'live',
    latest_number integer NOT NULL DEFAULT 0,
    version bigint NOT NULL DEFAULT 1,
    retired_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT profiles_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT profiles_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT profiles_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 1000),
    CONSTRAINT profiles_description_check CHECK (length(description) <= 500),
    CONSTRAINT profiles_platform_check CHECK (platform ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT profiles_state_check CHECK (state IN ('live', 'retired')),
    CONSTRAINT profiles_retired_at_check CHECK ((state = 'retired') = (retired_at IS NOT NULL)),
    CONSTRAINT profiles_latest_number_check CHECK (latest_number >= 0),
    CONSTRAINT profiles_version_check CHECK (version > 0)
);

-- One live profile per name of an Organization, in any case.
CREATE UNIQUE INDEX profiles_org_id_name_key_key ON devices.profiles (org_id, name_key) WHERE state = 'live';

SELECT kernel.wall('devices.profiles');

COMMENT ON TABLE devices.profiles IS 'class=operational; about=the configuration profiles of an Organization, each a name for a series of immutable versions';
COMMENT ON COLUMN devices.profiles.org_id IS 'class=operational';
COMMENT ON COLUMN devices.profiles.id IS 'class=operational';
COMMENT ON COLUMN devices.profiles.name IS 'class=operational';
COMMENT ON COLUMN devices.profiles.name_key IS 'class=operational; note=the name in lower case, as bytes';
COMMENT ON COLUMN devices.profiles.description IS 'class=operational';
COMMENT ON COLUMN devices.profiles.platform IS 'class=operational; note=the platform the profile is for, or any';
COMMENT ON COLUMN devices.profiles.state IS 'class=operational';
COMMENT ON COLUMN devices.profiles.latest_number IS 'class=operational; note=the number of the newest version, zero before the first';
COMMENT ON COLUMN devices.profiles.version IS 'class=operational';
COMMENT ON COLUMN devices.profiles.retired_at IS 'class=operational';
COMMENT ON COLUMN devices.profiles.created_at IS 'class=operational';
COMMENT ON COLUMN devices.profiles.updated_at IS 'class=operational';

-- A version of a profile: the settings as they were when the version was made, numbered from one. No statement of the module
-- changes the content, its checksum or the origin of a version; only retired_at is set, to stop the version being assigned anew.
-- The content is kept as text, not as jsonb, which would write numbers back in another form (1e2 as 100) than the one hashed.
-- The checksum is the SHA-256 of the content with its keys in order and no space, so a reviewer, an approval or an export can
-- bind to exactly this content. A version made from a repository names where (a commit and a path, say) in origin_ref.
CREATE TABLE devices.profile_versions (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    profile_id uuid NOT NULL,
    number integer NOT NULL,
    content text NOT NULL,
    content_sha256 text NOT NULL,
    origin text NOT NULL,
    origin_ref text,
    note text NOT NULL DEFAULT '',
    retired_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT profile_versions_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT profile_versions_profile_id_fkey FOREIGN KEY (org_id, profile_id) REFERENCES devices.profiles (org_id, id) ON DELETE CASCADE,
    CONSTRAINT profile_versions_number_check CHECK (number > 0),
    CONSTRAINT profile_versions_content_check CHECK (octet_length(content) BETWEEN 2 AND 65536),
    CONSTRAINT profile_versions_content_sha256_check CHECK (content_sha256 ~ '^[0-9a-f]{64}$'),
    CONSTRAINT profile_versions_origin_check CHECK (origin IN ('platform', 'repository')),
    CONSTRAINT profile_versions_origin_ref_check CHECK ((origin = 'repository') = (origin_ref IS NOT NULL) AND (origin_ref IS NULL OR length(origin_ref) BETWEEN 1 AND 200)),
    CONSTRAINT profile_versions_note_check CHECK (length(note) <= 500)
);

-- One number per version of a profile; the versions of a profile are listed in this order.
CREATE UNIQUE INDEX profile_versions_org_id_profile_id_number_key ON devices.profile_versions (org_id, profile_id, number);

SELECT kernel.wall('devices.profile_versions');

COMMENT ON TABLE devices.profile_versions IS 'class=operational; about=the immutable versions of the configuration profiles of an Organization';
COMMENT ON COLUMN devices.profile_versions.org_id IS 'class=operational';
COMMENT ON COLUMN devices.profile_versions.id IS 'class=operational';
COMMENT ON COLUMN devices.profile_versions.profile_id IS 'class=operational';
COMMENT ON COLUMN devices.profile_versions.number IS 'class=operational';
COMMENT ON COLUMN devices.profile_versions.content IS 'class=operational; note=the settings, required apps and update rules as a JSON object, kept as the text the checksum is of (keys in order, no space, each number as written) and shown as it is, at most 65536 bytes, with no secret in it: a setting that needs one names it by reference';
COMMENT ON COLUMN devices.profile_versions.content_sha256 IS 'class=operational; note=the SHA-256 of the content, in hexadecimal';
COMMENT ON COLUMN devices.profile_versions.origin IS 'class=operational; note=platform for a version written in the product, repository for one read from a repository';
COMMENT ON COLUMN devices.profile_versions.origin_ref IS 'class=operational; note=where in the repository the version was read, such as a commit and a path';
COMMENT ON COLUMN devices.profile_versions.note IS 'class=operational; note=why the version was made, in words';
COMMENT ON COLUMN devices.profile_versions.retired_at IS 'class=operational; note=when the version stopped being assignable';
COMMENT ON COLUMN devices.profile_versions.created_at IS 'class=operational';

-- A target: a name for the devices a rule over facts picks. The expression is kept as the person wrote it; nothing evaluates it
-- yet, and nothing here says which devices are members.
CREATE TABLE devices.targets (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    description text NOT NULL DEFAULT '',
    expression text NOT NULL,
    state text NOT NULL DEFAULT 'live',
    version bigint NOT NULL DEFAULT 1,
    retired_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT targets_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT targets_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT targets_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 1000),
    CONSTRAINT targets_description_check CHECK (length(description) <= 500),
    CONSTRAINT targets_expression_check CHECK (length(expression) BETWEEN 1 AND 1000),
    CONSTRAINT targets_state_check CHECK (state IN ('live', 'retired')),
    CONSTRAINT targets_retired_at_check CHECK ((state = 'retired') = (retired_at IS NOT NULL)),
    CONSTRAINT targets_version_check CHECK (version > 0)
);

CREATE UNIQUE INDEX targets_org_id_name_key_key ON devices.targets (org_id, name_key) WHERE state = 'live';

SELECT kernel.wall('devices.targets');

COMMENT ON TABLE devices.targets IS 'class=operational; about=the targets of an Organization: names for the devices a rule over facts picks';
COMMENT ON COLUMN devices.targets.org_id IS 'class=operational';
COMMENT ON COLUMN devices.targets.id IS 'class=operational';
COMMENT ON COLUMN devices.targets.name IS 'class=operational';
COMMENT ON COLUMN devices.targets.name_key IS 'class=operational; note=the name in lower case, as bytes';
COMMENT ON COLUMN devices.targets.description IS 'class=operational';
COMMENT ON COLUMN devices.targets.expression IS 'class=operational; note=the rule over facts, as written, not checked or evaluated yet';
COMMENT ON COLUMN devices.targets.state IS 'class=operational';
COMMENT ON COLUMN devices.targets.version IS 'class=operational';
COMMENT ON COLUMN devices.targets.retired_at IS 'class=operational';
COMMENT ON COLUMN devices.targets.created_at IS 'class=operational';
COMMENT ON COLUMN devices.targets.updated_at IS 'class=operational';

-- An assignment: one version of one profile for one target. A target has at most one live assignment of each profile; moving it
-- to another version of the profile is a change of the row, and ending it retires the row, which stays as the record.
CREATE TABLE devices.assignments (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    target_id uuid NOT NULL,
    profile_id uuid NOT NULL,
    profile_version_id uuid NOT NULL,
    state text NOT NULL DEFAULT 'live',
    version bigint NOT NULL DEFAULT 1,
    retired_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT assignments_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT assignments_target_id_fkey FOREIGN KEY (org_id, target_id) REFERENCES devices.targets (org_id, id) ON DELETE CASCADE,
    CONSTRAINT assignments_profile_id_fkey FOREIGN KEY (org_id, profile_id) REFERENCES devices.profiles (org_id, id) ON DELETE CASCADE,
    CONSTRAINT assignments_profile_version_id_fkey FOREIGN KEY (org_id, profile_version_id) REFERENCES devices.profile_versions (org_id, id) ON DELETE CASCADE,
    CONSTRAINT assignments_state_check CHECK (state IN ('live', 'retired')),
    CONSTRAINT assignments_retired_at_check CHECK ((state = 'retired') = (retired_at IS NOT NULL)),
    CONSTRAINT assignments_version_check CHECK (version > 0)
);

-- One live assignment of a profile to a target.
CREATE UNIQUE INDEX assignments_org_id_target_id_profile_id_key ON devices.assignments (org_id, target_id, profile_id) WHERE state = 'live';
-- The assignments of a target, in the order of their ids.
CREATE INDEX assignments_org_id_target_id_id_idx ON devices.assignments (org_id, target_id, id);
-- The live assignments of a profile, and of one of its versions.
CREATE INDEX assignments_org_id_profile_id_idx ON devices.assignments (org_id, profile_id) WHERE state = 'live';
CREATE INDEX assignments_org_id_profile_version_id_idx ON devices.assignments (org_id, profile_version_id) WHERE state = 'live';

SELECT kernel.wall('devices.assignments');

COMMENT ON TABLE devices.assignments IS 'class=operational; about=the versions of configuration profiles assigned to targets';
COMMENT ON COLUMN devices.assignments.org_id IS 'class=operational';
COMMENT ON COLUMN devices.assignments.id IS 'class=operational';
COMMENT ON COLUMN devices.assignments.target_id IS 'class=operational';
COMMENT ON COLUMN devices.assignments.profile_id IS 'class=operational';
COMMENT ON COLUMN devices.assignments.profile_version_id IS 'class=operational; note=the version of the profile the target is to have';
COMMENT ON COLUMN devices.assignments.state IS 'class=operational';
COMMENT ON COLUMN devices.assignments.version IS 'class=operational';
COMMENT ON COLUMN devices.assignments.retired_at IS 'class=operational';
COMMENT ON COLUMN devices.assignments.created_at IS 'class=operational';
COMMENT ON COLUMN devices.assignments.updated_at IS 'class=operational';
