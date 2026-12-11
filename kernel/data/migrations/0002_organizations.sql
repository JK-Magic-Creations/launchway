-- The Organizations: who exists in this installation, under which name and URL slug, in which state, and in which cell.
--
-- Global by necessity: the tenancy part reads this table before it knows an Organization (to turn a slug or an id into
-- one, and to say that an Organization lives in another cell), so it cannot sit behind the wall it is the key to. No
-- walled table has a foreign key to it (the wall names the Organization by its org_id column and nothing more): deleting
-- an Organization is a state change and a batched sweep, never a cascade.
--
-- The state moves along a short line, and the database refuses any other step. previous_state is the state before the
-- last change (empty for a new row); the transition CHECK allows only the pairs that are steps:
--   active    -> suspended, deleting
--   suspended -> active, deleting
--   deleting  -> deleted
-- deleted is the end: the row stays as a record, so the slug is never given to someone else.
CREATE TABLE kernel.organizations (
    id uuid NOT NULL,
    slug text NOT NULL,
    name text NOT NULL,
    state text NOT NULL DEFAULT 'active',
    previous_state text,
    home_cell text NOT NULL,
    create_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organizations_pkey PRIMARY KEY (id),
    CONSTRAINT organizations_slug_key UNIQUE (slug),
    CONSTRAINT organizations_create_key_key UNIQUE (create_key),
    CONSTRAINT organizations_slug_check CHECK (
        slug ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$'
        AND length(slug) BETWEEN 3 AND 40
        AND slug !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        AND slug NOT IN ('admin', 'api', 'app', 'assets', 'auth', 'billing', 'cell', 'console', 'dashboard', 'docs', 'git', 'health',
            'help', 'internal', 'kernel', 'login', 'logout', 'me', 'metrics', 'new', 'null', 'operator', 'organization',
            'organizations', 'root', 'settings', 'signup', 'static', 'status', 'support', 'system', 'undefined', 'www')
    ),
    CONSTRAINT organizations_name_check CHECK (length(name) BETWEEN 1 AND 100 AND name = btrim(name)),
    CONSTRAINT organizations_state_check CHECK (state IN ('active', 'suspended', 'deleting', 'deleted')),
    CONSTRAINT organizations_previous_state_check CHECK (previous_state IS NULL OR previous_state IN ('active', 'suspended', 'deleting')),
    CONSTRAINT organizations_transition_check CHECK (
        (previous_state IS NULL AND state = 'active')
        OR (previous_state = 'active' AND state IN ('suspended', 'deleting'))
        OR (previous_state = 'suspended' AND state IN ('active', 'deleting'))
        OR (previous_state = 'deleting' AND state = 'deleted')
    ),
    CONSTRAINT organizations_home_cell_check CHECK (home_cell ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$' AND length(home_cell) <= 40),
    CONSTRAINT organizations_create_key_check CHECK (create_key IS NULL OR length(create_key) BETWEEN 8 AND 128)
);

-- The sweep's work list: the Organizations being deleted, in id order. Almost every row is something else, so the index
-- holds almost nothing.
CREATE INDEX organizations_id_idx ON kernel.organizations (id) WHERE state = 'deleting';
