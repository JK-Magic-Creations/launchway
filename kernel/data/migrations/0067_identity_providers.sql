-- Signing in through an Organization's own OpenID Connect provider. An Organization connects a provider; a member links the account
-- they have there to the member they are here; from then on the provider's word that the account signed in starts a session.
--
-- The three tables are the Organization's: a connection, a link and a sign-in under way are read and changed only in a transaction
-- bound to it, and go with it. A link names the member and holds the provider's id of the account (its subject), sealed, with a blind
-- index to find it by. Nothing else a provider says is kept: no e-mail address, no name, no group and no token.

CREATE TABLE kernel.identity_connections (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    issuer text NOT NULL,
    client_name text NOT NULL,
    client_secret_sealed bytea NOT NULL,
    state text NOT NULL DEFAULT 'off',
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    checked_at timestamptz,
    CONSTRAINT identity_connections_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT identity_connections_name_key UNIQUE (org_id, name),
    CONSTRAINT identity_connections_name_check CHECK (length(name) BETWEEN 1 AND 60),
    CONSTRAINT identity_connections_issuer_check CHECK (issuer ~ '^https://' AND length(issuer) <= 256),
    CONSTRAINT identity_connections_client_name_check CHECK (length(client_name) BETWEEN 1 AND 255),
    CONSTRAINT identity_connections_state_check CHECK (state IN ('off', 'on')),
    CONSTRAINT identity_connections_checked_at_check CHECK (state = 'off' OR checked_at IS NOT NULL),
    CONSTRAINT identity_connections_client_secret_sealed_check CHECK (octet_length(client_secret_sealed) >= 62 AND get_byte(client_secret_sealed, 0) = 1)
);

SELECT kernel.wall('kernel.identity_connections');

COMMENT ON TABLE kernel.identity_connections IS 'class=secret; about=the OpenID Connect providers an Organization lets its members sign in through';
COMMENT ON COLUMN kernel.identity_connections.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.identity_connections.id IS 'class=operational';
COMMENT ON COLUMN kernel.identity_connections.name IS 'class=operational; note=what the Organization called the provider, shown on its sign-in page';
COMMENT ON COLUMN kernel.identity_connections.issuer IS 'class=operational; note=the address that names the provider, which never changes: another issuer is another connection';
COMMENT ON COLUMN kernel.identity_connections.client_name IS 'class=operational; note=the client id the provider gave this installation, which is public';
COMMENT ON COLUMN kernel.identity_connections.client_secret_sealed IS 'class=secret; enc=sealed; purpose=proving to the provider that a code is traded by this installation; retention=row-lifetime; note=never shown again once it is given';
COMMENT ON COLUMN kernel.identity_connections.state IS 'class=operational';
COMMENT ON COLUMN kernel.identity_connections.created_by IS 'class=operational; note=the member who made the connection, a random id';
COMMENT ON COLUMN kernel.identity_connections.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.identity_connections.checked_at IS 'class=operational; note=when the provider last answered as it must, which a connection needs before it is turned on';

-- The account a member has at a provider. An account is one member's, and a member has one account at a provider.
CREATE TABLE kernel.external_identities (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    connection_id uuid NOT NULL,
    member_id uuid NOT NULL,
    subject_sealed bytea NOT NULL,
    subject_bidx bytea NOT NULL,
    linked_at timestamptz NOT NULL,
    CONSTRAINT external_identities_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT external_identities_subject_key UNIQUE (org_id, connection_id, subject_bidx),
    CONSTRAINT external_identities_member_key UNIQUE (org_id, connection_id, member_id),
    CONSTRAINT external_identities_connection_id_fkey FOREIGN KEY (org_id, connection_id) REFERENCES kernel.identity_connections (org_id, id),
    CONSTRAINT external_identities_member_id_fkey FOREIGN KEY (org_id, member_id) REFERENCES kernel.members (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT external_identities_subject_sealed_check CHECK (octet_length(subject_sealed) >= 62 AND get_byte(subject_sealed, 0) = 1),
    CONSTRAINT external_identities_subject_bidx_check CHECK (octet_length(subject_bidx) = 33)
);

CREATE INDEX external_identities_org_id_member_id_idx ON kernel.external_identities (org_id, member_id);

SELECT kernel.wall('kernel.external_identities');

COMMENT ON TABLE kernel.external_identities IS 'class=personal; about=which account at a provider each member signs in with';
COMMENT ON COLUMN kernel.external_identities.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.external_identities.id IS 'class=operational';
COMMENT ON COLUMN kernel.external_identities.connection_id IS 'class=operational';
COMMENT ON COLUMN kernel.external_identities.member_id IS 'class=operational; note=a random id of the member in this Organization only';
COMMENT ON COLUMN kernel.external_identities.subject_sealed IS 'class=personal; enc=sealed; purpose=the id the provider gave the account, to match a sign-in to its member; retention=row-lifetime';
COMMENT ON COLUMN kernel.external_identities.subject_bidx IS 'class=personal; enc=blind; blind_of=subject_sealed; purpose=finding the member an account belongs to, by the connection, the issuer and the subject together; retention=row-lifetime';
COMMENT ON COLUMN kernel.external_identities.linked_at IS 'class=operational';

-- A trip to a provider under way: a sign-in, the link of an account, the acceptance of an invitation or a step-up. It is used once,
-- by the browser that started it, within minutes.
CREATE TABLE kernel.identity_ceremonies (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL,
    connection_id uuid NOT NULL,
    binding_sealed bytea NOT NULL,
    exchange_sealed bytea NOT NULL,
    session_id uuid,
    invitation_id uuid,
    return_path text NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    CONSTRAINT identity_ceremonies_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT identity_ceremonies_connection_id_fkey FOREIGN KEY (org_id, connection_id) REFERENCES kernel.identity_connections (org_id, id) ON DELETE CASCADE,
    CONSTRAINT identity_ceremonies_kind_check CHECK (kind IN ('sign_in', 'link', 'accept', 'step_up')),
    CONSTRAINT identity_ceremonies_session_check CHECK ((kind IN ('link', 'step_up')) = (session_id IS NOT NULL)),
    CONSTRAINT identity_ceremonies_invitation_check CHECK ((kind = 'accept') = (invitation_id IS NOT NULL)),
    CONSTRAINT identity_ceremonies_return_path_check CHECK (return_path ~ '^/' AND return_path !~ '^//' AND length(return_path) <= 512),
    CONSTRAINT identity_ceremonies_binding_sealed_check CHECK (octet_length(binding_sealed) >= 62 AND get_byte(binding_sealed, 0) = 1),
    CONSTRAINT identity_ceremonies_exchange_sealed_check CHECK (octet_length(exchange_sealed) >= 62 AND get_byte(exchange_sealed, 0) = 1)
);

CREATE INDEX identity_ceremonies_org_id_connection_id_idx ON kernel.identity_ceremonies (org_id, connection_id);
CREATE INDEX identity_ceremonies_org_id_expires_at_idx ON kernel.identity_ceremonies (org_id, expires_at);

SELECT kernel.wall('kernel.identity_ceremonies');

COMMENT ON TABLE kernel.identity_ceremonies IS 'class=secret; about=the trips of browsers to a provider under way, each used once';
COMMENT ON COLUMN kernel.identity_ceremonies.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.id IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.kind IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.connection_id IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.binding_sealed IS 'class=secret; enc=sealed; purpose=binding the trip to the browser that started it; retention=1d; note=the SHA-256 of the secret in the cookie';
COMMENT ON COLUMN kernel.identity_ceremonies.exchange_sealed IS 'class=secret; enc=sealed; purpose=the nonce the token must carry and the PKCE verifier that trades the code; retention=1d';
COMMENT ON COLUMN kernel.identity_ceremonies.session_id IS 'class=operational; note=the session that asked, for a link and a step-up';
COMMENT ON COLUMN kernel.identity_ceremonies.invitation_id IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.return_path IS 'class=operational; note=the page of this installation the browser goes to afterwards';
COMMENT ON COLUMN kernel.identity_ceremonies.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.identity_ceremonies.used_at IS 'class=operational';

-- The connection a session came through, so that turning the connection off ends it. Unset for a session a passkey started. The
-- column is no reference: the session is the installation's row and the connection an Organization's.
ALTER TABLE kernel.person_sessions ADD COLUMN connection_id uuid;
COMMENT ON COLUMN kernel.person_sessions.connection_id IS 'class=operational; note=the provider connection the session came through, unset for a session a passkey started';

-- How the person of a session last proved who they are. What a provider says is good for this session and never makes what outlives the
-- connection: a passkey and an SSH key are the person's in every Organization, and ask for a passkey's proof. Every session there was
-- before this file, and every one an older build starts, stands on a passkey. The file after this one adds the check of the two words.
ALTER TABLE kernel.person_sessions ADD COLUMN proved_by text DEFAULT 'passkey';
COMMENT ON COLUMN kernel.person_sessions.proved_by IS 'class=operational; note=how the person last proved who they are: passkey, or provider for the word of the connection the session came through';

-- The connection whose word stood behind the member who made a token: the token ends with the member's link and with the connection.
-- The column is no reference, because the row outlives the connection and says why the token ended.
ALTER TABLE kernel.tokens ADD COLUMN connection_id uuid;
COMMENT ON COLUMN kernel.tokens.connection_id IS 'class=operational; note=the provider connection a member had proved who they are through when they made the token, unset for one made after a passkey';

-- When the host last recovered the person. A recovery is for a person who lost control of their sign-in, so an account linked before
-- it signs in no more, in any Organization: a recovery runs in one Organization and cannot reach the links of the others.
ALTER TABLE kernel.people ADD COLUMN recovered_at timestamptz;
COMMENT ON COLUMN kernel.people.recovered_at IS 'class=operational; note=when the person was last recovered with a code of the host: an account linked before then signs in no more';
