-- Role servers: the records of the servers that do a role's work (a Git server, a device server) for the installation or for one
-- Organization, the replicas enrolled for each, and the join codes that enroll them. They belong to the installation, not to an
-- Organization's wall: a platform-run server serves many Organizations and has no owner, and a customer-run server's record must
-- outlive the Organization that owns it, so that the erasure the Organization is owed can be asked of the server and verified. For
-- that reason owner_org_id is a plain id with no foreign key: ending an Organization revokes its servers and never removes their
-- rows, and a later erasure step removes them once the server has erased what it held.

-- A role server. state is enrollment readiness only: pending until its first replica has reported its self-check, ready after, and
-- revoked for good. version counts changes of the row so a change can be made only to the row it was read from; grant_version is the
-- counter that invalidates the grants given before it.
CREATE TABLE kernel.role_servers (
    id uuid NOT NULL,
    role text NOT NULL,
    name text NOT NULL,
    run_by text NOT NULL,
    owner_org_id uuid,
    state text NOT NULL DEFAULT 'pending',
    grant_version int8 NOT NULL DEFAULT 1,
    version int8 NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz,
    revoke_reason text,
    CONSTRAINT role_servers_pkey PRIMARY KEY (id),
    CONSTRAINT role_servers_role_check CHECK (role ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT role_servers_name_check CHECK (name ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT role_servers_owner_check CHECK ((run_by = 'platform' AND owner_org_id IS NULL) OR (run_by = 'customer' AND owner_org_id IS NOT NULL)),
    CONSTRAINT role_servers_state_check CHECK (state IN ('pending', 'ready', 'revoked')),
    CONSTRAINT role_servers_grant_version_check CHECK (grant_version >= 1),
    CONSTRAINT role_servers_version_check CHECK (version >= 1),
    CONSTRAINT role_servers_revoked_check CHECK ((state = 'revoked') = (revoked_at IS NOT NULL) AND (revoked_at IS NULL) = (revoke_reason IS NULL) AND (revoke_reason IS NULL OR revoke_reason IN ('revoked', 'organization_deleted')))
);

-- Two servers of one role and one owner (or of none, for the platform's) never share a name while neither is revoked; a revoked
-- server's name may be used again.
CREATE UNIQUE INDEX role_servers_role_owner_name_key ON kernel.role_servers (role, coalesce(owner_org_id, '00000000-0000-0000-0000-000000000000'::uuid), name) WHERE state <> 'revoked';
CREATE INDEX role_servers_owner_org_id_id_idx ON kernel.role_servers (owner_org_id, id);
CREATE INDEX role_servers_live_owner_org_id_id_idx ON kernel.role_servers (owner_org_id, id) WHERE state <> 'revoked';

COMMENT ON TABLE kernel.role_servers IS 'class=operational; about=the role servers registered with this control plane, for the installation or for one Organization';
COMMENT ON COLUMN kernel.role_servers.id IS 'class=operational';
COMMENT ON COLUMN kernel.role_servers.role IS 'class=operational; note=the name of the role the server does, such as devices';
COMMENT ON COLUMN kernel.role_servers.name IS 'class=operational; note=a short address, not a display name';
COMMENT ON COLUMN kernel.role_servers.run_by IS 'class=operational; note=platform for a server the operator runs and customer for one an Organization runs';
COMMENT ON COLUMN kernel.role_servers.owner_org_id IS 'class=operational; note=the Organization that owns a customer-run server and none for a platform-run one, a plain id with no foreign key so the record outlives the Organization until its erasure is verified';
COMMENT ON COLUMN kernel.role_servers.state IS 'class=operational; note=enrollment readiness, not reachability';
COMMENT ON COLUMN kernel.role_servers.grant_version IS 'class=operational; note=the counter for invalidating older grants';
COMMENT ON COLUMN kernel.role_servers.version IS 'class=operational; note=the number of changes of the row, so a change is made only to the row that was read';
COMMENT ON COLUMN kernel.role_servers.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_servers.updated_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_servers.revoked_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_servers.revoke_reason IS 'class=operational; note=revoked by a person with the right, or the end of the owning Organization';

-- A replica: one process that does a server's work, with its own key. It joins pending and is active only after a person confirms
-- the fingerprint of its key; confirmed_by_kind and confirmed_by say who. A rejected replica and a revoked one are both revoked,
-- and revoke_reason says which.
CREATE TABLE kernel.role_replicas (
    id uuid NOT NULL,
    server_id uuid NOT NULL,
    public_key bytea NOT NULL,
    key_version int4 NOT NULL DEFAULT 1,
    key_expires_at timestamptz NOT NULL,
    state text NOT NULL DEFAULT 'pending',
    versions text[] NOT NULL,
    version int8 NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    confirmed_by_kind text,
    confirmed_by uuid,
    revoked_at timestamptz,
    revoke_reason text,
    CONSTRAINT role_replicas_pkey PRIMARY KEY (id),
    CONSTRAINT role_replicas_server_id_fkey FOREIGN KEY (server_id) REFERENCES kernel.role_servers (id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT role_replicas_public_key_check CHECK (octet_length(public_key) = 32),
    CONSTRAINT role_replicas_public_key_key UNIQUE (public_key),
    CONSTRAINT role_replicas_key_version_check CHECK (key_version >= 1),
    CONSTRAINT role_replicas_state_check CHECK (state IN ('pending', 'active', 'revoked')),
    CONSTRAINT role_replicas_versions_check CHECK (versions::text ~ '^\{"[a-z][a-z0-9-]{0,39} [0-9]{1,4}\.[0-9]{1,4}"(,"[a-z][a-z0-9-]{0,39} [0-9]{1,4}\.[0-9]{1,4}"){0,7}\}$'),
    CONSTRAINT role_replicas_version_check CHECK (version >= 1),
    CONSTRAINT role_replicas_confirmed_check CHECK ((confirmed_at IS NULL) = (confirmed_by_kind IS NULL) AND (confirmed_at IS NULL) = (confirmed_by IS NULL)),
    CONSTRAINT role_replicas_confirmed_by_kind_check CHECK (confirmed_by_kind IN ('person', 'operator', 'system')),
    CONSTRAINT role_replicas_state_confirmed_check CHECK ((state <> 'pending' OR confirmed_at IS NULL) AND (state <> 'active' OR confirmed_at IS NOT NULL)),
    CONSTRAINT role_replicas_revoked_check CHECK ((state = 'revoked') = (revoked_at IS NOT NULL) AND (revoked_at IS NULL) = (revoke_reason IS NULL) AND (revoke_reason IS NULL OR revoke_reason IN ('revoked', 'rejected', 'server_revoked', 'organization_deleted')))
);

CREATE INDEX role_replicas_server_id_id_idx ON kernel.role_replicas (server_id, id);
CREATE INDEX role_replicas_live_server_id_id_idx ON kernel.role_replicas (server_id, id) WHERE state <> 'revoked';
CREATE INDEX role_replicas_revoked_at_idx ON kernel.role_replicas (revoked_at) WHERE revoked_at IS NOT NULL;

COMMENT ON TABLE kernel.role_replicas IS 'class=operational; about=the replicas enrolled for each role server';
COMMENT ON COLUMN kernel.role_replicas.id IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.server_id IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.public_key IS 'class=operational; note=the public key from which the confirmation fingerprint is derived';
COMMENT ON COLUMN kernel.role_replicas.key_version IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.key_expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.state IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.versions IS 'class=operational; note=the protocol versions the replica advertised at join, each a role name and a major and minor number';
COMMENT ON COLUMN kernel.role_replicas.version IS 'class=operational; note=the number of changes of the row, so a change is made only to the row that was read';
COMMENT ON COLUMN kernel.role_replicas.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.updated_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.confirmed_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.confirmed_by_kind IS 'class=operational; note=person for a member of the owning Organization, operator for the operator of the installation and system for the host of a server that runs in the same process';
COMMENT ON COLUMN kernel.role_replicas.confirmed_by IS 'class=operational; note=the member or operator who confirmed the fingerprint of the key';
COMMENT ON COLUMN kernel.role_replicas.revoked_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.revoke_reason IS 'class=operational';

-- A code names its server, and through it its role. Only the sealed verifier of its secret is kept, never the code.
CREATE TABLE kernel.role_join_codes (
    id uuid NOT NULL,
    server_id uuid NOT NULL,
    verifier_sealed bytea NOT NULL,
    uses int4 NOT NULL,
    uses_left int4 NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    voided_at timestamptz,
    issued_by_kind text NOT NULL,
    issued_by uuid NOT NULL,
    CONSTRAINT role_join_codes_pkey PRIMARY KEY (id),
    CONSTRAINT role_join_codes_server_id_fkey FOREIGN KEY (server_id) REFERENCES kernel.role_servers (id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT role_join_codes_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1),
    CONSTRAINT role_join_codes_uses_check CHECK (uses BETWEEN 1 AND 1000),
    CONSTRAINT role_join_codes_uses_left_check CHECK (uses_left BETWEEN 0 AND uses),
    CONSTRAINT role_join_codes_expires_at_check CHECK (expires_at > created_at AND expires_at <= created_at + interval '7 days'),
    CONSTRAINT role_join_codes_issued_by_kind_check CHECK (issued_by_kind IN ('person', 'service', 'agent', 'operator', 'system'))
);

CREATE INDEX role_join_codes_server_id_id_idx ON kernel.role_join_codes (server_id, id);
CREATE INDEX role_join_codes_expires_at_idx ON kernel.role_join_codes (expires_at);

COMMENT ON TABLE kernel.role_join_codes IS 'class=secret; about=join code verifiers for replicas of one server';
COMMENT ON COLUMN kernel.role_join_codes.id IS 'class=operational; note=the id the code text carries: a code is found by it, never by its secret';
COMMENT ON COLUMN kernel.role_join_codes.server_id IS 'class=operational';
COMMENT ON COLUMN kernel.role_join_codes.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of a join code; retention=row-lifetime; note=the SHA-256 of the secret, sealed under the installation key for a platform-run server or the owning Organization key for a customer-run one, with the row id as the row';
COMMENT ON COLUMN kernel.role_join_codes.uses IS 'class=operational; note=how many replicas the code may enroll';
COMMENT ON COLUMN kernel.role_join_codes.uses_left IS 'class=operational';
COMMENT ON COLUMN kernel.role_join_codes.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_join_codes.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_join_codes.voided_at IS 'class=operational';
COMMENT ON COLUMN kernel.role_join_codes.issued_by_kind IS 'class=operational; note=the kind of actor that issued the code: a person, a service or an agent of the owning Organization, the operator of the installation or the system, for a server that runs in the same process';
COMMENT ON COLUMN kernel.role_join_codes.issued_by IS 'class=operational';
