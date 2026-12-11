-- A tiny example table that follows every convention of the data layer. It exists only for tests: it shows a
-- table of an Organization (org_id first, in the key and the unique index), a status with a CHECK, a time as
-- timestamptz, and the row-level security that is enabled and forced.
CREATE SCHEMA fixture;

CREATE TABLE fixture.widgets (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    state text NOT NULL DEFAULT 'new',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT widgets_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT widgets_name_check CHECK (length(name) <= 100),
    CONSTRAINT widgets_state_check CHECK (state IN ('new', 'ready', 'retired'))
);

CREATE UNIQUE INDEX widgets_org_id_name_key ON fixture.widgets (org_id, name);

ALTER TABLE fixture.widgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE fixture.widgets FORCE ROW LEVEL SECURITY;
CREATE POLICY org_only ON fixture.widgets
    USING (org_id = nullif(current_setting('launchway.org', true), '')::uuid)
    WITH CHECK (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
