-- The second part of the inventory: the names an Organization gives the levels, the identifier schemes it defines and the identifiers
-- Products and Projects carry, and the custom fields it defines with their values. There is no single identifier column: an
-- Organization has as many schemes as its other systems have kinds of identifier, and uniqueness inside a scheme is held by a partial
-- unique index, so two writers at once cannot both take a value.
CREATE TABLE inventory.level_names (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    level text NOT NULL,
    singular text NOT NULL,
    plural text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT level_names_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT level_names_level_check CHECK (level IN ('product', 'project', 'component')),
    CONSTRAINT level_names_singular_check CHECK (length(singular) BETWEEN 1 AND 40),
    CONSTRAINT level_names_plural_check CHECK (length(plural) BETWEEN 1 AND 40),
    CONSTRAINT level_names_version_check CHECK (version > 0)
);

CREATE UNIQUE INDEX level_names_org_id_level_key ON inventory.level_names (org_id, level);

SELECT kernel.wall('inventory.level_names');

CREATE TABLE inventory.identifier_schemes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    key text NOT NULL,
    label text NOT NULL,
    pattern text,
    is_unique boolean NOT NULL DEFAULT false,
    levels text[] NOT NULL,
    required_levels text[] NOT NULL DEFAULT '{}',
    retired_at timestamptz,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT identifier_schemes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT identifier_schemes_key_check CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
    CONSTRAINT identifier_schemes_label_check CHECK (length(label) BETWEEN 1 AND 80),
    CONSTRAINT identifier_schemes_pattern_check CHECK (pattern IS NULL OR length(pattern) BETWEEN 1 AND 200),
    CONSTRAINT identifier_schemes_levels_check CHECK (levels <@ ARRAY['product', 'project', 'component']::text[] AND levels <> '{}'),
    CONSTRAINT identifier_schemes_required_check CHECK (required_levels <@ levels),
    CONSTRAINT identifier_schemes_version_check CHECK (version > 0)
);

CREATE UNIQUE INDEX identifier_schemes_org_id_key_key ON inventory.identifier_schemes (org_id, key);

SELECT kernel.wall('inventory.identifier_schemes');

CREATE TABLE inventory.identifiers (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    level text NOT NULL,
    subject_id uuid NOT NULL,
    scheme_id uuid NOT NULL,
    path bytea NOT NULL DEFAULT '',
    value text NOT NULL,
    is_unique boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT identifiers_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT identifiers_scheme_id_fkey FOREIGN KEY (org_id, scheme_id) REFERENCES inventory.identifier_schemes (org_id, id) ON DELETE CASCADE,
    CONSTRAINT identifiers_level_check CHECK (level IN ('product', 'project', 'component')),
    CONSTRAINT identifiers_value_check CHECK (length(value) BETWEEN 1 AND 200)
);

-- A record carries a value of a scheme once.
CREATE UNIQUE INDEX identifiers_org_id_subject_id_scheme_id_value_key ON inventory.identifiers (org_id, subject_id, scheme_id, value);
-- A value held by one record only in its scheme, where the scheme asks for it: two writers of one value at once, one is refused.
CREATE UNIQUE INDEX identifiers_org_id_scheme_id_value_key ON inventory.identifiers (org_id, scheme_id, value) WHERE is_unique;
-- The records that carry a value, for the filter of the list.
CREATE INDEX identifiers_org_id_scheme_id_value_path_idx ON inventory.identifiers (org_id, scheme_id, value, path, subject_id);

SELECT kernel.wall('inventory.identifiers');

CREATE TABLE inventory.field_definitions (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    level text NOT NULL,
    key text NOT NULL,
    label text NOT NULL,
    type text NOT NULL,
    choices text[] NOT NULL DEFAULT '{}',
    is_required boolean NOT NULL DEFAULT false,
    editable_by text NOT NULL DEFAULT 'manager',
    retired_at timestamptz,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT field_definitions_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT field_definitions_level_check CHECK (level IN ('product', 'project', 'component')),
    CONSTRAINT field_definitions_key_check CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
    CONSTRAINT field_definitions_label_check CHECK (length(label) BETWEEN 1 AND 80),
    CONSTRAINT field_definitions_type_check CHECK (type IN ('text', 'choice', 'number', 'date', 'person', 'group', 'yes_no', 'link')),
    CONSTRAINT field_definitions_choices_check CHECK ((type = 'choice') = (choices <> '{}')),
    CONSTRAINT field_definitions_editable_by_check CHECK (editable_by IN ('manager', 'owner')),
    CONSTRAINT field_definitions_version_check CHECK (version > 0)
);

CREATE UNIQUE INDEX field_definitions_org_id_level_key_key ON inventory.field_definitions (org_id, level, key);

SELECT kernel.wall('inventory.field_definitions');

CREATE TABLE inventory.field_values (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    definition_id uuid NOT NULL,
    level text NOT NULL,
    subject_id uuid NOT NULL,
    path bytea NOT NULL DEFAULT '',
    value text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT field_values_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT field_values_definition_id_fkey FOREIGN KEY (org_id, definition_id) REFERENCES inventory.field_definitions (org_id, id) ON DELETE CASCADE,
    CONSTRAINT field_values_level_check CHECK (level IN ('product', 'project', 'component')),
    CONSTRAINT field_values_value_check CHECK (length(value) BETWEEN 1 AND 500)
);

-- A record has one value of a field.
CREATE UNIQUE INDEX field_values_org_id_subject_id_definition_id_key ON inventory.field_values (org_id, subject_id, definition_id);
-- The records that hold a value of a field, for the filter of the list.
CREATE INDEX field_values_org_id_definition_id_value_path_idx ON inventory.field_values (org_id, definition_id, value, path, subject_id);

SELECT kernel.wall('inventory.field_values');

COMMENT ON TABLE inventory.level_names IS 'class=operational; about=the names an Organization gives the levels of its inventory, in place of the defaults';
COMMENT ON COLUMN inventory.level_names.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.level_names.id IS 'class=operational';
COMMENT ON COLUMN inventory.level_names.level IS 'class=operational; note=product, project or component';
COMMENT ON COLUMN inventory.level_names.singular IS 'class=operational; note=the name of one record of the level';
COMMENT ON COLUMN inventory.level_names.plural IS 'class=operational; note=the name of many records of the level';
COMMENT ON COLUMN inventory.level_names.version IS 'class=operational';
COMMENT ON COLUMN inventory.level_names.updated_at IS 'class=operational';
COMMENT ON TABLE inventory.identifier_schemes IS 'class=operational; about=the kinds of external identifier an Organization defines, such as the number another system gives a Project';
COMMENT ON COLUMN inventory.identifier_schemes.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.identifier_schemes.id IS 'class=operational';
COMMENT ON COLUMN inventory.identifier_schemes.key IS 'class=operational; note=the stable lower-case key the API names the scheme by';
COMMENT ON COLUMN inventory.identifier_schemes.label IS 'class=operational; note=the name people read for the scheme';
COMMENT ON COLUMN inventory.identifier_schemes.pattern IS 'class=operational; note=a regular expression a whole value must match, when set';
COMMENT ON COLUMN inventory.identifier_schemes.is_unique IS 'class=operational; note=whether a value is held by one record only in the scheme, held by the database';
COMMENT ON COLUMN inventory.identifier_schemes.levels IS 'class=operational; note=the levels whose records may carry the scheme';
COMMENT ON COLUMN inventory.identifier_schemes.required_levels IS 'class=operational; note=the levels whose records must carry the scheme';
COMMENT ON COLUMN inventory.identifier_schemes.retired_at IS 'class=operational; note=when the scheme was retired so no new value is given, null while in use';
COMMENT ON COLUMN inventory.identifier_schemes.version IS 'class=operational';
COMMENT ON COLUMN inventory.identifier_schemes.created_at IS 'class=operational';
COMMENT ON COLUMN inventory.identifier_schemes.updated_at IS 'class=operational';
COMMENT ON TABLE inventory.identifiers IS 'class=operational; about=the external identifiers of Products and Projects, one row each';
COMMENT ON COLUMN inventory.identifiers.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.identifiers.id IS 'class=operational';
COMMENT ON COLUMN inventory.identifiers.level IS 'class=operational; note=product or project';
COMMENT ON COLUMN inventory.identifiers.subject_id IS 'class=operational; note=the id of the Product or Project';
COMMENT ON COLUMN inventory.identifiers.scheme_id IS 'class=operational; note=the id of the scheme';
COMMENT ON COLUMN inventory.identifiers.path IS 'class=operational; note=the path of the Project, empty for a Product, as it was at the last write of its facts';
COMMENT ON COLUMN inventory.identifiers.value IS 'class=operational; note=the identifier as the other system gives it, no secret';
COMMENT ON COLUMN inventory.identifiers.is_unique IS 'class=operational; note=a copy of the scheme flag, so the database holds a value unique within its scheme';
COMMENT ON COLUMN inventory.identifiers.created_at IS 'class=operational';
COMMENT ON TABLE inventory.field_definitions IS 'class=operational; about=the custom fields an Organization defines for the records of a level';
COMMENT ON COLUMN inventory.field_definitions.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.field_definitions.id IS 'class=operational';
COMMENT ON COLUMN inventory.field_definitions.level IS 'class=operational; note=product or project';
COMMENT ON COLUMN inventory.field_definitions.key IS 'class=operational; note=the stable lower-case key the API names the field by';
COMMENT ON COLUMN inventory.field_definitions.label IS 'class=operational; note=the name people read for the field';
COMMENT ON COLUMN inventory.field_definitions.type IS 'class=operational; note=text, choice, number, date, person, group, yes_no or link';
COMMENT ON COLUMN inventory.field_definitions.choices IS 'class=operational; note=the values a choice field takes';
COMMENT ON COLUMN inventory.field_definitions.is_required IS 'class=operational; note=whether a record must have a value';
COMMENT ON COLUMN inventory.field_definitions.editable_by IS 'class=operational; note=manager for anyone who may manage the inventory, owner for the owner of the record only';
COMMENT ON COLUMN inventory.field_definitions.retired_at IS 'class=operational; note=when the field was retired so no new value is given, null while in use';
COMMENT ON COLUMN inventory.field_definitions.version IS 'class=operational';
COMMENT ON COLUMN inventory.field_definitions.created_at IS 'class=operational';
COMMENT ON COLUMN inventory.field_definitions.updated_at IS 'class=operational';
COMMENT ON TABLE inventory.field_values IS 'class=operational; about=the values of custom fields on Products and Projects, in the canonical text of their type';
COMMENT ON COLUMN inventory.field_values.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.field_values.id IS 'class=operational';
COMMENT ON COLUMN inventory.field_values.definition_id IS 'class=operational; note=the id of the field definition';
COMMENT ON COLUMN inventory.field_values.level IS 'class=operational; note=product or project';
COMMENT ON COLUMN inventory.field_values.subject_id IS 'class=operational; note=the id of the Product or Project';
COMMENT ON COLUMN inventory.field_values.path IS 'class=operational; note=the path of the Project, empty for a Product, as it was at the last write of its facts';
COMMENT ON COLUMN inventory.field_values.value IS 'class=operational; note=the value as canonical text, no secret';
COMMENT ON COLUMN inventory.field_values.updated_at IS 'class=operational';
