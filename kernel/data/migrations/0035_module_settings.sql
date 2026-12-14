-- The values an operator gave one Organization for the settings of a module, where the module's declaration allows an
-- Organization's own value. A setting with no row here has the cell's value: the server's configuration, or the declared
-- default. The kernel checks a value against the declaration before it is written, and again when it is read.
--
-- Walled, not global, as the limits are: a value is read in the transaction of the work it bounds, under the wall, and the
-- deletion sweep removes the Organization's values with the rest. A value is stored in the clear: the declaration refuses a
-- setting of any class but operational and public. Writing one is the operator's act, through the tenancy part, recorded in
-- the installation's trail by the same transaction.
CREATE TABLE kernel.module_settings (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    module text NOT NULL,
    name text NOT NULL,
    value text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT module_settings_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT module_settings_org_id_module_name_key UNIQUE (org_id, module, name),
    CONSTRAINT module_settings_module_check CHECK (module ~ '^[a-z][a-z0-9]{1,30}$'),
    CONSTRAINT module_settings_name_check CHECK (name ~ '^[a-z][a-z0-9_]{0,63}$'),
    CONSTRAINT module_settings_value_check CHECK (char_length(value) <= 1024)
);

SELECT kernel.wall('kernel.module_settings');

COMMENT ON TABLE kernel.module_settings IS 'class=operational; about=the value an operator gave one Organization for a setting of a module';
COMMENT ON COLUMN kernel.module_settings.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.module_settings.id IS 'class=operational';
COMMENT ON COLUMN kernel.module_settings.module IS 'class=operational';
COMMENT ON COLUMN kernel.module_settings.name IS 'class=operational';
COMMENT ON COLUMN kernel.module_settings.value IS 'class=operational; note=only settings of the operational and public classes have values here';
COMMENT ON COLUMN kernel.module_settings.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.module_settings.updated_at IS 'class=operational';
