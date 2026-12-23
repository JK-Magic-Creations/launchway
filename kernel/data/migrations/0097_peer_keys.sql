-- The keys of the installation by which the servers of one cell prove to one another who they are (crypt.PurposePeer): they
-- seal nothing, and each server derives from them the certificates it shows and accepts. Wrapped as the keys of the directory
-- are (kernel.directory_keys).
CREATE TABLE kernel.peer_keys (
    id uuid NOT NULL,
    version int4 NOT NULL,
    state text NOT NULL,
    kek_ref text NOT NULL,
    key_wrapped bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz,
    CONSTRAINT peer_keys_pkey PRIMARY KEY (id),
    CONSTRAINT peer_keys_version_key UNIQUE (version),
    CONSTRAINT peer_keys_version_check CHECK (version >= 1),
    CONSTRAINT peer_keys_state_check CHECK (state IN ('active', 'retired')),
    CONSTRAINT peer_keys_kek_ref_check CHECK (length(kek_ref) BETWEEN 1 AND 500),
    CONSTRAINT peer_keys_key_wrapped_check CHECK (octet_length(key_wrapped) BETWEEN 1 AND 2048)
);

-- Exactly one active key.
CREATE UNIQUE INDEX peer_keys_active_key ON kernel.peer_keys (state) WHERE state = 'active';

COMMENT ON TABLE kernel.peer_keys IS 'class=secret; about=the wrapped keys by which the servers of one cell know one another';
COMMENT ON COLUMN kernel.peer_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.peer_keys.version IS 'class=operational';
COMMENT ON COLUMN kernel.peer_keys.state IS 'class=operational';
COMMENT ON COLUMN kernel.peer_keys.kek_ref IS 'class=operational; note=the name of a key-encryption key at the key service, which holds the key itself';
COMMENT ON COLUMN kernel.peer_keys.key_wrapped IS 'class=secret; enc=wrapped';
COMMENT ON COLUMN kernel.peer_keys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.peer_keys.retired_at IS 'class=operational';
