-- The Organizations: who exists in this installation, under which name and URL slug, in which state, and in which cell.
--
-- Global by necessity: the tenancy part reads this table before it knows an Organization (to turn a slug or an id into
-- one, and to say that an Organization lives in another cell), so it cannot sit behind the wall it is the key to. No
-- walled table has a foreign key to it (the wall names the Organization by its org_id column and nothing more): deleting
-- an Organization is a state change and a batched sweep, never a cascade.
--
-- The state moves along a short line, and the database refuses any other step, twice: the transition CHECK below (the
-- pair of the old and the new state) and the guard trigger further down (which compares OLD and NEW itself, so a statement
-- that wrote the pair by hand cannot jump a step either). previous_state is the state before the last change (empty for a
-- new row):
--   active    -> suspended, deleting
--   suspended -> active, deleting
--   deleting  -> deleted
-- deleted is the end: the row stays as a record, so the slug is never given to someone else, and nothing revives it.
CREATE TABLE kernel.organizations (
    id uuid NOT NULL,
    slug text NOT NULL,
    name text NOT NULL,
    state text NOT NULL DEFAULT 'active',
    previous_state text,
    home_cell text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organizations_pkey PRIMARY KEY (id),
    CONSTRAINT organizations_slug_key UNIQUE (slug),
    CONSTRAINT organizations_slug_check CHECK (
        slug ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$'
        AND length(slug) BETWEEN 3 AND 40
        AND slug !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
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
    CONSTRAINT organizations_home_cell_check CHECK (home_cell ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$' AND length(home_cell) <= 40)
);

-- The list for an operator is a keyset walk of one cell's Organizations in id order; one for a state other than the default
-- walks the small index of the Organizations that are not active. The list of the active ones has an index of its own: deleted
-- rows are kept for ever, so a cell can come to hold mostly deleted ones, and the walk of the active must not read them to
-- skip them.
CREATE INDEX organizations_home_cell_id_idx ON kernel.organizations (home_cell, id);
CREATE INDEX organizations_home_cell_active_id_idx ON kernel.organizations (home_cell, id) WHERE state = 'active';
CREATE INDEX organizations_home_cell_state_id_idx ON kernel.organizations (home_cell, state, id) WHERE state <> 'active';

-- The words no Organization may take as its slug, because the product's own addresses and words use them. A table, not a
-- CHECK, so a word can be added later without a migration: adding a word blocks new Organizations from taking it and does
-- not rename the ones that already hold it. The tenancy part puts the kernel's own list here when it starts.
CREATE TABLE kernel.reserved_slugs (
    id uuid NOT NULL,
    word text NOT NULL,
    reason text NOT NULL,
    added_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT reserved_slugs_pkey PRIMARY KEY (id),
    CONSTRAINT reserved_slugs_word_key UNIQUE (word),
    CONSTRAINT reserved_slugs_word_check CHECK (word ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$' AND length(word) <= 40),
    CONSTRAINT reserved_slugs_reason_check CHECK (length(reason) BETWEEN 1 AND 200)
);

-- The idempotency keys of Organization creation. A key belongs to the principal that made the request (a key another
-- principal chose is another key), remembers what it made (the slug and name, so a replay with other parameters is a
-- conflict) and expires, so the table does not grow for ever: expired keys are removed in batches by a job, and the keys
-- of an Organization go when its deletion begins.
CREATE TABLE kernel.organization_create_keys (
    id uuid NOT NULL,
    principal text NOT NULL,
    idem_key text NOT NULL,
    organization_id uuid NOT NULL,
    slug text NOT NULL,
    name text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_create_keys_pkey PRIMARY KEY (id),
    CONSTRAINT organization_create_keys_principal_idem_key_key UNIQUE (principal, idem_key),
    CONSTRAINT organization_create_keys_principal_check CHECK (length(principal) BETWEEN 1 AND 200),
    CONSTRAINT organization_create_keys_idem_key_check CHECK (length(idem_key) BETWEEN 8 AND 128)
);
CREATE INDEX organization_create_keys_expires_at_idx ON kernel.organization_create_keys (expires_at);
CREATE INDEX organization_create_keys_organization_id_idx ON kernel.organization_create_keys (organization_id);

-- The audit trail of the kernel's global work, written by the same transaction as the change it records (an outbox): the
-- record exists if and only if the change does. The events part reads it in id order (ids are time-ordered) and removes
-- what it has taken over.
CREATE TABLE kernel.audit_outbox (
    id uuid NOT NULL,
    recorded_at timestamptz NOT NULL,
    cell text NOT NULL,
    reason text NOT NULL,
    subject_id uuid,
    CONSTRAINT audit_outbox_pkey PRIMARY KEY (id),
    CONSTRAINT audit_outbox_cell_check CHECK (cell ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$' AND length(cell) <= 40),
    CONSTRAINT audit_outbox_reason_check CHECK (length(reason) BETWEEN 1 AND 100)
);

-- The guard of the table of Organizations. It refuses, whoever asks (the owner too):
--   a slug that is a reserved word, on insert;
--   a new Organization that is not active, or that has a previous state, on insert (it begins at the start of the line);
--   a change to id, slug, home cell or creation time (an Organization keeps its address for its whole life);
--   a state that is not the next step of the line, and a revival of a deleted Organization;
--   a previous_state written by hand (it is set here, from the state the row had);
--   removing the row.
-- Each refusal is a check violation naming the rule, so the caller can tell them apart by the constraint name.
CREATE FUNCTION kernel.organizations_guard() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $guard$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'an Organization is never removed: deleted is a state' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_never_removed';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF EXISTS (SELECT 1 FROM kernel.reserved_slugs r WHERE r.word = NEW.slug) THEN
            RAISE EXCEPTION 'the slug is a reserved word' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_slug_reserved';
        END IF;
        IF NEW.state <> 'active' OR NEW.previous_state IS NOT NULL THEN
            RAISE EXCEPTION 'a new Organization is active and has no previous state' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_new_active';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.id <> OLD.id OR NEW.slug <> OLD.slug OR NEW.home_cell <> OLD.home_cell OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'an Organization keeps its id, slug, cell and creation time' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_immutable';
    END IF;
    IF NEW.state <> OLD.state THEN
        IF NOT ((OLD.state = 'active' AND NEW.state IN ('suspended', 'deleting'))
                OR (OLD.state = 'suspended' AND NEW.state IN ('active', 'deleting'))
                OR (OLD.state = 'deleting' AND NEW.state = 'deleted')) THEN
            RAISE EXCEPTION 'that is not a step of the line of states' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_step';
        END IF;
        NEW.previous_state := OLD.state;
    ELSE
        NEW.previous_state := OLD.previous_state;
    END IF;
    RETURN NEW;
END
$guard$;

CREATE TRIGGER organizations_guard BEFORE INSERT OR UPDATE OR DELETE ON kernel.organizations
    FOR EACH ROW EXECUTE FUNCTION kernel.organizations_guard();
