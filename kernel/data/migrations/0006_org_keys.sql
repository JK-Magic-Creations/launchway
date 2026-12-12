-- The data keys of Organizations, wrapped by a key-encryption key that the key service (kernel/crypt) holds, never by the database.
-- One row for each version of each key: the key that seals values ('data') and the key that makes blind indexes ('index'). A key
-- is active until the next version replaces it, then retired (it still opens what it sealed), and destroyed when the Organization's
-- keys are shredded (the wrapped bytes are removed and the row stays, so the keys cannot be made again).
--
-- The table is behind the wall: a transaction bound to one Organization sees its keys and no other's.
CREATE TABLE kernel.org_keys (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    purpose text NOT NULL,
    version int4 NOT NULL,
    state text NOT NULL,
    kek_ref text NOT NULL,
    key_wrapped bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    rewrapped_at timestamptz,
    retired_at timestamptz,
    CONSTRAINT org_keys_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT org_keys_org_id_purpose_version_key UNIQUE (org_id, purpose, version),
    CONSTRAINT org_keys_purpose_check CHECK (purpose IN ('data', 'index')),
    CONSTRAINT org_keys_version_check CHECK (version >= 1),
    CONSTRAINT org_keys_state_check CHECK (state IN ('active', 'retired', 'destroyed')),
    CONSTRAINT org_keys_kek_ref_check CHECK (length(kek_ref) BETWEEN 1 AND 500),
    CONSTRAINT org_keys_key_wrapped_check CHECK ((state = 'destroyed') = (key_wrapped IS NULL) AND (key_wrapped IS NULL OR octet_length(key_wrapped) <= 2048))
);

-- Exactly one active key for each purpose.
CREATE UNIQUE INDEX org_keys_org_id_purpose_active_key ON kernel.org_keys (org_id, purpose) WHERE state = 'active';

-- A destroyed key stays destroyed: no statement, whoever writes it, changes a row that is destroyed. The rows are removed only
-- when the Organization's deletion is swept.
CREATE FUNCTION kernel.org_keys_destroyed_stay() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $stay$
BEGIN
    IF OLD.state = 'destroyed' THEN
        RAISE EXCEPTION 'a destroyed key stays destroyed' USING ERRCODE = 'check_violation', CONSTRAINT = 'org_keys_destroyed_stay';
    END IF;
    RETURN NEW;
END
$stay$;

CREATE TRIGGER org_keys_destroyed_stay BEFORE UPDATE ON kernel.org_keys
    FOR EACH ROW EXECUTE FUNCTION kernel.org_keys_destroyed_stay();

SELECT kernel.wall('kernel.org_keys');

COMMENT ON TABLE kernel.org_keys IS 'class=secret; about=the wrapped data keys and index keys of each Organization';
COMMENT ON COLUMN kernel.org_keys.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.purpose IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.version IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.state IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.kek_ref IS 'class=operational; note=the name of a key-encryption key at the key service, which holds the key itself';
COMMENT ON COLUMN kernel.org_keys.key_wrapped IS 'class=secret; enc=wrapped';
COMMENT ON COLUMN kernel.org_keys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.rewrapped_at IS 'class=operational';
COMMENT ON COLUMN kernel.org_keys.retired_at IS 'class=operational';
