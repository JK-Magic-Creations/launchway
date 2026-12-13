-- The installation's operator signs in. Every table here belongs to the installation, not to an Organization, so none of them
-- sits behind the wall; each is listed with its reason in quality/rules.json:
--
--   directory_keys    the keys that seal the identity part's own values, which belong to no Organization
--   operators         the operator is in no Organization: it administers the installation
--   operator_passkeys the operator's passkeys, as the operator's
--   host_codes        a one-time code made on the host, before any operator or Organization exists
--   ceremonies        a sign-in starts before anyone is known, and so before any Organization is
--   sessions          an operator's session spans the installation
--   access_feed       one feed for the cell: what every server reads to drop the sessions that ended
--
-- No secret is held in the clear. A session, a host code and the cookie of a ceremony are each a random secret the caller holds;
-- the table keeps only the SHA-256 of it, sealed under the directory's data key with the row's id as the row, and a lookup goes
-- by the row's id, then opens and compares in constant time. The handle a passkey carries for its operator is the operator's
-- and is sealed the same way. Nothing of a person is stored besides: an operator has no name or address here.

-- The keys of the directory: the data key that seals the identity part's values. The same envelope, provider and reference
-- policy as an Organization's keys (kernel.org_keys); a key is wrapped by a key-encryption key that the key service holds.
CREATE TABLE kernel.directory_keys (
    id uuid NOT NULL,
    purpose text NOT NULL,
    version int4 NOT NULL,
    state text NOT NULL,
    kek_ref text NOT NULL,
    key_wrapped bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz,
    CONSTRAINT directory_keys_pkey PRIMARY KEY (id),
    CONSTRAINT directory_keys_purpose_version_key UNIQUE (purpose, version),
    CONSTRAINT directory_keys_purpose_check CHECK (purpose IN ('data', 'index')),
    CONSTRAINT directory_keys_version_check CHECK (version >= 1),
    CONSTRAINT directory_keys_state_check CHECK (state IN ('active', 'retired')),
    CONSTRAINT directory_keys_kek_ref_check CHECK (length(kek_ref) BETWEEN 1 AND 500),
    CONSTRAINT directory_keys_key_wrapped_check CHECK (octet_length(key_wrapped) BETWEEN 1 AND 2048)
);

-- Exactly one active key for each purpose.
CREATE UNIQUE INDEX directory_keys_purpose_active_key ON kernel.directory_keys (purpose) WHERE state = 'active';

COMMENT ON TABLE kernel.directory_keys IS 'class=secret; about=the wrapped keys that seal the values of the identity part, which belong to no Organization';
COMMENT ON COLUMN kernel.directory_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.directory_keys.purpose IS 'class=operational';
COMMENT ON COLUMN kernel.directory_keys.version IS 'class=operational';
COMMENT ON COLUMN kernel.directory_keys.state IS 'class=operational';
COMMENT ON COLUMN kernel.directory_keys.kek_ref IS 'class=operational; note=the name of a key-encryption key at the key service, which holds the key itself';
COMMENT ON COLUMN kernel.directory_keys.key_wrapped IS 'class=secret; enc=wrapped';
COMMENT ON COLUMN kernel.directory_keys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.directory_keys.retired_at IS 'class=operational';

-- An operator of the installation. origin says how it came: the first operator, made with the code the host issued when no
-- operator existed. The partial unique index lets exactly one row have that origin, so two browsers that race with one code
-- make one operator.
CREATE TABLE kernel.operators (
    id uuid NOT NULL,
    state text NOT NULL DEFAULT 'active',
    origin text NOT NULL,
    handle_sealed bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT operators_pkey PRIMARY KEY (id),
    CONSTRAINT operators_state_check CHECK (state IN ('active')),
    CONSTRAINT operators_origin_check CHECK (origin IN ('first_operator')),
    CONSTRAINT operators_handle_sealed_check CHECK (octet_length(handle_sealed) >= 62 AND get_byte(handle_sealed, 0) = 1)
);

CREATE UNIQUE INDEX operators_origin_first_key ON kernel.operators (origin) WHERE origin = 'first_operator';

COMMENT ON TABLE kernel.operators IS 'class=personal; about=the operators of the installation, who administer it and are in no Organization';
COMMENT ON COLUMN kernel.operators.id IS 'class=operational; note=a random id the identity part gives the operator, never a name or an address';
COMMENT ON COLUMN kernel.operators.state IS 'class=operational';
COMMENT ON COLUMN kernel.operators.origin IS 'class=operational';
COMMENT ON COLUMN kernel.operators.handle_sealed IS 'class=personal; enc=sealed; purpose=the user handle a passkey carries for its operator, to match a sign-in to the operator; retention=row-lifetime';
COMMENT ON COLUMN kernel.operators.created_at IS 'class=operational';

-- A passkey of an operator: the public key the authenticator made, and what is needed to verify a signature with it. The
-- credential id is the authenticator's random handle for the key; it is unique across the installation, so one key cannot
-- be registered twice.
CREATE TABLE kernel.operator_passkeys (
    id uuid NOT NULL,
    operator_id uuid NOT NULL,
    credential bytea NOT NULL,
    public_key bytea NOT NULL,
    algorithm int4 NOT NULL,
    sign_count bigint NOT NULL DEFAULT 0,
    aaguid uuid NOT NULL,
    is_backup_eligible bool NOT NULL,
    is_backed_up bool NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    CONSTRAINT operator_passkeys_pkey PRIMARY KEY (id),
    CONSTRAINT operator_passkeys_credential_key UNIQUE (credential),
    CONSTRAINT operator_passkeys_operator_id_fkey FOREIGN KEY (operator_id) REFERENCES kernel.operators (id),
    CONSTRAINT operator_passkeys_credential_check CHECK (octet_length(credential) BETWEEN 16 AND 1023),
    CONSTRAINT operator_passkeys_public_key_check CHECK (octet_length(public_key) BETWEEN 32 AND 1024),
    CONSTRAINT operator_passkeys_algorithm_check CHECK (algorithm IN (-7, -8, -257)),
    CONSTRAINT operator_passkeys_sign_count_check CHECK (sign_count BETWEEN 0 AND 4294967295)
);

CREATE INDEX operator_passkeys_operator_id_idx ON kernel.operator_passkeys (operator_id);

COMMENT ON TABLE kernel.operator_passkeys IS 'class=operational; about=the passkeys of the operators, each a public key and its signature counter';
COMMENT ON COLUMN kernel.operator_passkeys.id IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.operator_id IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.credential IS 'class=operational; note=the credential id: the random handle the authenticator gave the key, meaningful to this installation only';
COMMENT ON COLUMN kernel.operator_passkeys.public_key IS 'class=public; note=a public key in COSE form';
COMMENT ON COLUMN kernel.operator_passkeys.algorithm IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.sign_count IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.aaguid IS 'class=operational; note=the model of authenticator as it said, never verified (attestation none)';
COMMENT ON COLUMN kernel.operator_passkeys.is_backup_eligible IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.is_backed_up IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.operator_passkeys.last_used_at IS 'class=operational';

-- A one-time code made by a command run on the host. It lives ten minutes, is used once, and is voided by five wrong tries or
-- by a newer code: at most one code is live at a time (live is 1 on that row and null on every other, and the unique index
-- holds it). purpose says what it is for; operator_id names the operator a recovery code enrols a passkey for.
CREATE TABLE kernel.host_codes (
    id uuid NOT NULL,
    purpose text NOT NULL,
    operator_id uuid,
    verifier_sealed bytea NOT NULL,
    live int2,
    attempts int4 NOT NULL DEFAULT 0,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    voided_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT host_codes_pkey PRIMARY KEY (id),
    CONSTRAINT host_codes_live_key UNIQUE (live),
    CONSTRAINT host_codes_purpose_check CHECK (purpose IN ('first_operator', 'operator_recovery')),
    CONSTRAINT host_codes_operator_id_check CHECK ((purpose = 'operator_recovery') = (operator_id IS NOT NULL)),
    CONSTRAINT host_codes_live_check CHECK (live = 1 AND used_at IS NULL AND voided_at IS NULL OR live IS NULL),
    CONSTRAINT host_codes_attempts_check CHECK (attempts >= 0),
    CONSTRAINT host_codes_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX host_codes_created_at_idx ON kernel.host_codes (created_at);

COMMENT ON TABLE kernel.host_codes IS 'class=secret; about=the one-time codes the host issues to make the first operator or to recover one';
COMMENT ON COLUMN kernel.host_codes.id IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.purpose IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.operator_id IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking a code the host issued; retention=1d; note=the SHA-256 of the code, sealed with the row id as the row';
COMMENT ON COLUMN kernel.host_codes.live IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.attempts IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.used_at IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.voided_at IS 'class=operational';
COMMENT ON COLUMN kernel.host_codes.created_at IS 'class=operational';

-- A passkey ceremony under way: the challenge the server sent, used once, within five minutes. A ceremony started before
-- anyone is known (setup, sign-in) is bound to the browser that started it by a cookie whose SHA-256 is sealed in
-- binding_sealed; one started from a session (step-up, a new passkey) is bound to that session. A registration keeps the user
-- handle the passkey is made for, sealed, until it ends.
CREATE TABLE kernel.ceremonies (
    id uuid NOT NULL,
    kind text NOT NULL,
    challenge bytea NOT NULL,
    binding_sealed bytea,
    handle_sealed bytea,
    session_id uuid,
    host_code_id uuid,
    operator_id uuid,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ceremonies_pkey PRIMARY KEY (id),
    CONSTRAINT ceremonies_kind_check CHECK (kind IN ('setup', 'sign_in', 'step_up', 'add_passkey')),
    CONSTRAINT ceremonies_challenge_check CHECK (octet_length(challenge) = 32),
    CONSTRAINT ceremonies_binding_check CHECK ((binding_sealed IS NULL) = (session_id IS NOT NULL)),
    CONSTRAINT ceremonies_host_code_id_check CHECK ((kind = 'setup') = (host_code_id IS NOT NULL)),
    CONSTRAINT ceremonies_handle_check CHECK ((kind IN ('setup', 'add_passkey')) = (handle_sealed IS NOT NULL)),
    CONSTRAINT ceremonies_binding_sealed_check CHECK (octet_length(binding_sealed) >= 62 AND get_byte(binding_sealed, 0) = 1),
    CONSTRAINT ceremonies_handle_sealed_check CHECK (octet_length(handle_sealed) >= 62 AND get_byte(handle_sealed, 0) = 1)
);

CREATE INDEX ceremonies_expires_at_idx ON kernel.ceremonies (expires_at);

COMMENT ON TABLE kernel.ceremonies IS 'class=secret; about=the passkey ceremonies under way, each a challenge used once';
COMMENT ON COLUMN kernel.ceremonies.id IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.kind IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.challenge IS 'class=operational; note=random bytes sent to the browser to be signed, which sign nothing by themselves';
COMMENT ON COLUMN kernel.ceremonies.binding_sealed IS 'class=secret; enc=sealed; purpose=binding a ceremony to the browser that started it; retention=1d; note=the SHA-256 of the cookie of the ceremony, sealed with the row id as the row';
COMMENT ON COLUMN kernel.ceremonies.handle_sealed IS 'class=personal; enc=sealed; purpose=the user handle a passkey being registered is made for, until the registration ends; retention=1d';
COMMENT ON COLUMN kernel.ceremonies.session_id IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.host_code_id IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.operator_id IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.used_at IS 'class=operational';
COMMENT ON COLUMN kernel.ceremonies.created_at IS 'class=operational';

-- A session of an operator. The cookie carries the row's id and a random secret; the row keeps the SHA-256 of the secret,
-- sealed. authenticated_at is the time of the last passkey assertion (sign-in or step-up). A session ends at expires_at, after
-- the idle time since last_seen_at, or when ended_at is set (sign-out, revocation, rotation), and every end writes a row of the
-- feed in the same transaction.
CREATE TABLE kernel.sessions (
    id uuid NOT NULL,
    operator_id uuid NOT NULL,
    verifier_sealed bytea NOT NULL,
    authenticated_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    ended_at timestamptz,
    end_reason text,
    CONSTRAINT sessions_pkey PRIMARY KEY (id),
    CONSTRAINT sessions_operator_id_fkey FOREIGN KEY (operator_id) REFERENCES kernel.operators (id),
    CONSTRAINT sessions_end_reason_check CHECK ((ended_at IS NULL) = (end_reason IS NULL) AND (end_reason IS NULL OR end_reason IN ('signed_out', 'revoked', 'rotated', 'recovery'))),
    CONSTRAINT sessions_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX sessions_operator_id_idx ON kernel.sessions (operator_id);
CREATE INDEX sessions_expires_at_idx ON kernel.sessions (expires_at);

COMMENT ON TABLE kernel.sessions IS 'class=secret; about=the sessions of the operators';
COMMENT ON COLUMN kernel.sessions.id IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.operator_id IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of a session cookie; retention=1d; note=the SHA-256 of the secret, sealed with the row id as the row';
COMMENT ON COLUMN kernel.sessions.authenticated_at IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.last_seen_at IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.ended_at IS 'class=operational';
COMMENT ON COLUMN kernel.sessions.end_reason IS 'class=operational';

-- What every server of the cell reads once a second to drop what it holds in memory: a session that ended, or every session of
-- an operator. txid is the id of the writing transaction (pg_current_xact_id, 64 bits, never wraps). A transaction that a reader's
-- snapshot does not see has an id at or above that snapshot's xmin, however long it ran or late it committed, so a reader that
-- reads again every row from its last snapshot's xmin up sees every row; no clock or duration is assumed. txn_at only ages the
-- rows out: they are kept an hour.
CREATE TABLE kernel.access_feed (
    id uuid NOT NULL,
    txn_at timestamptz NOT NULL DEFAULT now(),
    txid int8 NOT NULL,
    kind text NOT NULL,
    session_id uuid,
    operator_id uuid,
    CONSTRAINT access_feed_pkey PRIMARY KEY (id),
    CONSTRAINT access_feed_kind_check CHECK (kind IN ('session_ended', 'operator_sessions_ended')),
    CONSTRAINT access_feed_target_check CHECK ((kind = 'session_ended') = (session_id IS NOT NULL) AND (kind = 'operator_sessions_ended') = (operator_id IS NOT NULL))
);

CREATE INDEX access_feed_txn_at_idx ON kernel.access_feed (txn_at);
CREATE INDEX access_feed_txid_idx ON kernel.access_feed (txid, id);

COMMENT ON TABLE kernel.access_feed IS 'class=operational; about=the sessions that ended, read by every server of the cell to drop them from memory';
COMMENT ON COLUMN kernel.access_feed.id IS 'class=operational';
COMMENT ON COLUMN kernel.access_feed.txn_at IS 'class=operational';
COMMENT ON COLUMN kernel.access_feed.txid IS 'class=operational';
COMMENT ON COLUMN kernel.access_feed.kind IS 'class=operational';
COMMENT ON COLUMN kernel.access_feed.session_id IS 'class=operational';
COMMENT ON COLUMN kernel.access_feed.operator_id IS 'class=operational';

-- A change to an operator, a passkey or a key of the directory is recorded in the installation's trail: the database refuses it
-- in a transaction marked as housekeeping, which records nothing (kernel.refuse_unrecorded).
CREATE TRIGGER directory_keys_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.directory_keys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER operators_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.operators
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER operator_passkeys_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.operator_passkeys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
