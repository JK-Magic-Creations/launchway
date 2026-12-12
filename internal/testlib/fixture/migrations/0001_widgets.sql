-- A tiny example table that follows every convention of the data layer. It exists only for tests: it shows a
-- table of an Organization (org_id first, in the key and the unique index), a status with a CHECK, a time as
-- timestamptz, and the row-level security that is enabled and forced.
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

SELECT kernel.wall('fixture.widgets');

COMMENT ON TABLE fixture.widgets IS 'class=operational; about=the widgets of the data layer test fixture';
COMMENT ON COLUMN fixture.widgets.org_id IS 'class=operational';
COMMENT ON COLUMN fixture.widgets.id IS 'class=operational';
COMMENT ON COLUMN fixture.widgets.name IS 'class=operational; note=a made up word that a test chooses, the name of no one and nothing';
COMMENT ON COLUMN fixture.widgets.state IS 'class=operational';
COMMENT ON COLUMN fixture.widgets.created_at IS 'class=operational';
