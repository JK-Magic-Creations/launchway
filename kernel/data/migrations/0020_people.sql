-- People sign in to the Organizations they are members of. A person is one of the installation, not of an Organization: the same
-- person, with the same passkeys, can be a member of several. So the person, their passkeys, their sessions and ceremonies, the
-- codes the host issues to recover them, the feed of their ended sessions and changed memberships, and the link from a person to
-- each membership are global tables, each listed with its reason in quality/rules.json:
--
--   people               a person signs in once, whichever Organization they then work in
--   person_passkeys      the person's passkeys, as the person's
--   memberships          which member of which Organization a person is: what a sign-in looks up, and the one link between them
--   person_codes         a one-time code made on the host to recover a person, before they can sign in
--   person_ceremonies    a sign-in starts before the person is known
--   person_sessions      a session is the person's, bound to one Organization and the member they are in it
--   person_feed          one feed for the cell: what every server reads to drop sessions and rights from memory
--
-- An Organization knows its members only by the member's own random id. The walled table of members holds no reference to the
-- person, no name and no address: nothing an Organization holds leads to the person, to their other memberships or to any other
-- Organization. Only the global memberships table joins a person to a member.
--
-- No secret is held in the clear: a session, a code, an invitation and the cookie of a ceremony are each a random secret the
-- caller holds, and the row keeps only the SHA-256 of it, sealed with the row's id as the row (under the directory's key for a
-- global table, under the Organization's key for its invitations). No name and no e-mail address of a person is stored.

CREATE TABLE kernel.people (
    id uuid NOT NULL,
    state text NOT NULL DEFAULT 'active',
    handle_sealed bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    unattached_at timestamptz,
    CONSTRAINT people_pkey PRIMARY KEY (id),
    CONSTRAINT people_state_check CHECK (state IN ('active')),
    CONSTRAINT people_handle_sealed_check CHECK (octet_length(handle_sealed) >= 62 AND get_byte(handle_sealed, 0) = 1)
);

COMMENT ON TABLE kernel.people IS 'class=personal; about=the people who sign in to the Organizations of the installation';
COMMENT ON COLUMN kernel.people.id IS 'class=operational; note=a pseudonymous reference to a person: a random id the identity part gives the person, never a name or an address, and never shown to an Organization: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.people.state IS 'class=operational';
COMMENT ON COLUMN kernel.people.handle_sealed IS 'class=personal; enc=sealed; purpose=the user handle a passkey carries for its person, to match a sign-in to the person; retention=row-lifetime';
COMMENT ON COLUMN kernel.people.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.people.unattached_at IS 'class=operational; note=when the person was left a member of no Organization, after which the person and their passkeys, sessions and codes are removed in a day';

CREATE INDEX people_unattached_at_idx ON kernel.people (unattached_at) WHERE unattached_at IS NOT NULL;

-- A passkey of a person, as kernel.operator_passkeys is an operator's. The credential id is unique among the people's passkeys.
CREATE TABLE kernel.person_passkeys (
    id uuid NOT NULL,
    person_id uuid NOT NULL,
    credential bytea NOT NULL,
    public_key bytea NOT NULL,
    algorithm int4 NOT NULL,
    sign_count bigint NOT NULL DEFAULT 0,
    aaguid uuid NOT NULL,
    is_backup_eligible bool NOT NULL,
    is_backed_up bool NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    CONSTRAINT person_passkeys_pkey PRIMARY KEY (id),
    CONSTRAINT person_passkeys_credential_key UNIQUE (credential),
    CONSTRAINT person_passkeys_person_id_fkey FOREIGN KEY (person_id) REFERENCES kernel.people (id),
    CONSTRAINT person_passkeys_credential_check CHECK (octet_length(credential) BETWEEN 16 AND 1023),
    CONSTRAINT person_passkeys_public_key_check CHECK (octet_length(public_key) BETWEEN 32 AND 1024),
    CONSTRAINT person_passkeys_algorithm_check CHECK (algorithm IN (-7, -8, -257)),
    CONSTRAINT person_passkeys_sign_count_check CHECK (sign_count BETWEEN 0 AND 4294967295)
);

CREATE INDEX person_passkeys_person_id_idx ON kernel.person_passkeys (person_id);

COMMENT ON TABLE kernel.person_passkeys IS 'class=operational; about=the passkeys of the people, each a public key and its signature counter';
COMMENT ON COLUMN kernel.person_passkeys.id IS 'class=operational';
COMMENT ON COLUMN kernel.person_passkeys.person_id IS 'class=operational; note=a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.person_passkeys.credential IS 'class=operational; note=the credential id: the random handle the authenticator gave the key, meaningful to this installation only';
COMMENT ON COLUMN kernel.person_passkeys.public_key IS 'class=public; note=a public key in COSE form';
COMMENT ON COLUMN kernel.person_passkeys.algorithm IS 'class=operational';
COMMENT ON COLUMN kernel.person_passkeys.sign_count IS 'class=operational';
COMMENT ON COLUMN kernel.person_passkeys.aaguid IS 'class=operational; note=the model of authenticator as it said, never verified (attestation none)';
COMMENT ON COLUMN kernel.person_passkeys.is_backup_eligible IS 'class=operational';
COMMENT ON COLUMN kernel.person_passkeys.is_backed_up IS 'class=operational';
COMMENT ON COLUMN kernel.person_passkeys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_passkeys.last_used_at IS 'class=operational';

-- Which member of which Organization a person is: one row per membership, the only place a person and a member are joined. A
-- person is at most one member of an Organization.
CREATE TABLE kernel.memberships (
    person_id uuid NOT NULL,
    organization_id uuid NOT NULL,
    member_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT memberships_pkey PRIMARY KEY (person_id, organization_id),
    CONSTRAINT memberships_member_key UNIQUE (organization_id, member_id),
    CONSTRAINT memberships_person_id_fkey FOREIGN KEY (person_id) REFERENCES kernel.people (id)
);

COMMENT ON TABLE kernel.memberships IS 'class=operational; about=which member of which Organization each person is, by random ids only';
COMMENT ON COLUMN kernel.memberships.person_id IS 'class=operational; note=a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.memberships.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.memberships.member_id IS 'class=operational';
COMMENT ON COLUMN kernel.memberships.created_at IS 'class=operational';

-- A one-time code made by a command run on the host to recover a person who lost every passkey, for one membership: as the host's
-- codes for operators, ten minutes, used once, at most one live; wrong tries never void it.
CREATE TABLE kernel.person_codes (
    id uuid NOT NULL,
    person_id uuid NOT NULL,
    organization_id uuid NOT NULL,
    verifier_sealed bytea NOT NULL,
    live int2,
    attempts int4 NOT NULL DEFAULT 0,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    voided_at timestamptz,
    reason text NOT NULL,
    note_sealed bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT person_codes_pkey PRIMARY KEY (id),
    CONSTRAINT person_codes_live_key UNIQUE (person_id, live),
    CONSTRAINT person_codes_reason_check CHECK (reason IN ('lost_passkeys', 'compromised_passkey', 'other')),
    CONSTRAINT person_codes_note_sealed_check CHECK (octet_length(note_sealed) >= 62 AND get_byte(note_sealed, 0) = 1),
    CONSTRAINT person_codes_person_id_fkey FOREIGN KEY (person_id) REFERENCES kernel.people (id),
    CONSTRAINT person_codes_live_check CHECK (live = 1 AND used_at IS NULL AND voided_at IS NULL OR live IS NULL),
    CONSTRAINT person_codes_attempts_check CHECK (attempts >= 0),
    CONSTRAINT person_codes_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX person_codes_created_at_idx ON kernel.person_codes (created_at);
CREATE INDEX person_codes_person_id_idx ON kernel.person_codes (person_id);

COMMENT ON TABLE kernel.person_codes IS 'class=secret; about=the one-time codes the host issues to recover a person who lost every passkey';
COMMENT ON COLUMN kernel.person_codes.id IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.person_id IS 'class=operational; note=a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.person_codes.organization_id IS 'class=operational; note=the Organization the person signs in to once recovered';
COMMENT ON COLUMN kernel.person_codes.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking a code the host issued; retention=1d; note=the SHA-256 of the code, sealed with the row id as the row';
COMMENT ON COLUMN kernel.person_codes.live IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.attempts IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.used_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.voided_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_codes.reason IS 'class=operational; note=one of a closed list';
COMMENT ON COLUMN kernel.person_codes.note_sealed IS 'class=personal; enc=sealed; purpose=why the host recovered a person, in the words of the host operator; retention=1d; note=sealed under the directory key with the row id as the row';

-- A passkey ceremony of a person under way, as kernel.ceremonies is an operator's. A ceremony started before anyone is known
-- (accepting an invitation, signing in, recovering) is bound to the browser by a cookie whose SHA-256 is sealed in
-- binding_sealed; one started from a session (step-up, a new passkey) is bound to that session. organization_id is the Organization the
-- ceremony signs in to; invitation_id the invitation it accepts; code_id the host's code it recovers with.
CREATE TABLE kernel.person_ceremonies (
    id uuid NOT NULL,
    kind text NOT NULL,
    challenge bytea NOT NULL,
    binding_sealed bytea,
    handle_sealed bytea,
    session_id uuid,
    organization_id uuid,
    invitation_id uuid,
    code_id uuid,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT person_ceremonies_pkey PRIMARY KEY (id),
    CONSTRAINT person_ceremonies_kind_check CHECK (kind IN ('accept', 'sign_in', 'recover', 'step_up', 'add_passkey')),
    CONSTRAINT person_ceremonies_challenge_check CHECK (octet_length(challenge) = 32),
    CONSTRAINT person_ceremonies_binding_check CHECK ((binding_sealed IS NULL) = (session_id IS NOT NULL)),
    CONSTRAINT person_ceremonies_session_check CHECK ((kind IN ('step_up', 'add_passkey')) = (session_id IS NOT NULL)),
    CONSTRAINT person_ceremonies_organization_id_check CHECK ((kind IN ('accept', 'sign_in', 'recover')) = (organization_id IS NOT NULL)),
    CONSTRAINT person_ceremonies_invitation_id_check CHECK ((kind = 'accept') = (invitation_id IS NOT NULL)),
    CONSTRAINT person_ceremonies_code_id_check CHECK ((kind = 'recover') = (code_id IS NOT NULL)),
    CONSTRAINT person_ceremonies_handle_check CHECK ((kind IN ('accept', 'recover', 'add_passkey')) = (handle_sealed IS NOT NULL)),
    CONSTRAINT person_ceremonies_binding_sealed_check CHECK (octet_length(binding_sealed) >= 62 AND get_byte(binding_sealed, 0) = 1),
    CONSTRAINT person_ceremonies_handle_sealed_check CHECK (octet_length(handle_sealed) >= 62 AND get_byte(handle_sealed, 0) = 1)
);

CREATE INDEX person_ceremonies_expires_at_idx ON kernel.person_ceremonies (expires_at);

COMMENT ON TABLE kernel.person_ceremonies IS 'class=secret; about=the passkey ceremonies of people under way, each a challenge used once';
COMMENT ON COLUMN kernel.person_ceremonies.id IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.kind IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.challenge IS 'class=operational; note=random bytes sent to the browser to be signed, which sign nothing by themselves';
COMMENT ON COLUMN kernel.person_ceremonies.binding_sealed IS 'class=secret; enc=sealed; purpose=binding a ceremony to the browser that started it; retention=1d; note=the SHA-256 of the cookie of the ceremony, sealed with the row id as the row';
COMMENT ON COLUMN kernel.person_ceremonies.handle_sealed IS 'class=personal; enc=sealed; purpose=the user handle a passkey being registered is made for, until the registration ends; retention=1d';
COMMENT ON COLUMN kernel.person_ceremonies.session_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.invitation_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.code_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.used_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_ceremonies.created_at IS 'class=operational';

-- A session of a person, bound to one Organization and to the member the person is in it. The cookie carries the row's id and a
-- random secret; the row keeps the SHA-256 of the secret, sealed. It ends as an operator's does, and also when the member or the
-- Organization goes; every end writes a row of the feed in the same transaction.
CREATE TABLE kernel.person_sessions (
    id uuid NOT NULL,
    person_id uuid NOT NULL,
    organization_id uuid NOT NULL,
    member_id uuid NOT NULL,
    verifier_sealed bytea NOT NULL,
    authenticated_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    ended_at timestamptz,
    end_reason text,
    CONSTRAINT person_sessions_pkey PRIMARY KEY (id),
    CONSTRAINT person_sessions_person_id_fkey FOREIGN KEY (person_id) REFERENCES kernel.people (id),
    CONSTRAINT person_sessions_end_reason_check CHECK ((ended_at IS NULL) = (end_reason IS NULL) AND (end_reason IS NULL OR end_reason IN ('signed_out', 'revoked', 'rotated', 'recovery', 'organization_gone'))),
    CONSTRAINT person_sessions_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX person_sessions_person_id_idx ON kernel.person_sessions (person_id);
CREATE INDEX person_sessions_organization_id_idx ON kernel.person_sessions (organization_id) WHERE ended_at IS NULL;
CREATE INDEX person_sessions_expires_at_idx ON kernel.person_sessions (expires_at);

COMMENT ON TABLE kernel.person_sessions IS 'class=secret; about=the sessions of the people, each bound to one Organization';
COMMENT ON COLUMN kernel.person_sessions.id IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.person_id IS 'class=operational; note=a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.person_sessions.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.member_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of a session cookie; retention=1d; note=the SHA-256 of the secret, sealed with the row id as the row';
COMMENT ON COLUMN kernel.person_sessions.authenticated_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.last_seen_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.ended_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_sessions.end_reason IS 'class=operational';

-- What every server of the cell reads once a second, as kernel.access_feed, for people: a session that ended, every session of a
-- person or of an Organization, and a member whose rights changed (their role, or the state of their Organization). Read in the
-- same snapshot as kernel.access_feed, by the id of the writing transaction.
CREATE TABLE kernel.person_feed (
    id uuid NOT NULL,
    txn_at timestamptz NOT NULL DEFAULT now(),
    txid int8 NOT NULL,
    kind text NOT NULL,
    session_id uuid,
    person_id uuid,
    organization_id uuid,
    member_id uuid,
    CONSTRAINT person_feed_pkey PRIMARY KEY (id),
    CONSTRAINT person_feed_kind_check CHECK (kind IN ('session_ended', 'person_sessions_ended', 'organization_changed', 'member_changed')),
    CONSTRAINT person_feed_target_check CHECK (
        (kind = 'session_ended') = (session_id IS NOT NULL)
        AND (kind = 'person_sessions_ended') = (person_id IS NOT NULL)
        AND (kind IN ('organization_changed', 'member_changed')) = (organization_id IS NOT NULL)
        AND (kind = 'member_changed') = (member_id IS NOT NULL))
);

CREATE INDEX person_feed_txn_at_idx ON kernel.person_feed (txn_at);
CREATE INDEX person_feed_txid_idx ON kernel.person_feed (txid, id);

COMMENT ON TABLE kernel.person_feed IS 'class=operational; about=the sessions of people that ended and the rights that changed, read by every server of the cell to drop them from memory';
COMMENT ON COLUMN kernel.person_feed.id IS 'class=operational';
COMMENT ON COLUMN kernel.person_feed.txn_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_feed.txid IS 'class=operational';
COMMENT ON COLUMN kernel.person_feed.kind IS 'class=operational';
COMMENT ON COLUMN kernel.person_feed.session_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_feed.person_id IS 'class=operational; note=a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.person_feed.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.person_feed.member_id IS 'class=operational';

-- A member of an Organization: its own random id, the built-in role it holds and how it came. Nothing here names the person.
CREATE TABLE kernel.members (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    role text NOT NULL,
    state text NOT NULL DEFAULT 'active',
    origin text NOT NULL,
    joined_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT members_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT members_role_check CHECK (role IN ('owner', 'viewer')),
    CONSTRAINT members_state_check CHECK (state IN ('active')),
    CONSTRAINT members_origin_check CHECK (origin IN ('first_owner'))
);

CREATE INDEX members_org_id_role_idx ON kernel.members (org_id, role);

SELECT kernel.wall('kernel.members');

COMMENT ON TABLE kernel.members IS 'class=operational; about=the members of an Organization, each known to it by its own random id and role only';
COMMENT ON COLUMN kernel.members.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.members.id IS 'class=operational; note=a random id of the member in this Organization only: the person has another in each Organization';
COMMENT ON COLUMN kernel.members.role IS 'class=operational';
COMMENT ON COLUMN kernel.members.state IS 'class=operational';
COMMENT ON COLUMN kernel.members.origin IS 'class=operational';
COMMENT ON COLUMN kernel.members.joined_at IS 'class=operational';

-- An invitation to become a member of the Organization with a role: a link whose secret the row keeps only as a sealed SHA-256.
-- The first Owner's invitation is made with the Organization; at most one is live (live is 1 on it), and a new one voids it.
CREATE TABLE kernel.invitations (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    purpose text NOT NULL,
    role text NOT NULL,
    verifier_sealed bytea NOT NULL,
    live int2,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    voided_at timestamptz,
    member_id uuid,
    attempts int4 NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT invitations_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT invitations_attempts_check CHECK (attempts >= 0),
    CONSTRAINT invitations_live_key UNIQUE (org_id, live),
    CONSTRAINT invitations_purpose_check CHECK (purpose IN ('first_owner')),
    CONSTRAINT invitations_role_check CHECK (role IN ('owner', 'viewer')),
    CONSTRAINT invitations_live_check CHECK (live = 1 AND used_at IS NULL AND voided_at IS NULL OR live IS NULL),
    CONSTRAINT invitations_used_check CHECK ((used_at IS NULL) = (member_id IS NULL)),
    CONSTRAINT invitations_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

SELECT kernel.wall('kernel.invitations');

COMMENT ON TABLE kernel.invitations IS 'class=secret; about=the invitations to become a member of an Organization';
COMMENT ON COLUMN kernel.invitations.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.id IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.purpose IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.role IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of an invitation link; retention=row-lifetime; note=the SHA-256 of the secret, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN kernel.invitations.live IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.used_at IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.voided_at IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.member_id IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.invitations.attempts IS 'class=operational; note=the wrong tries of the link from every address together';

-- What an Organization's ledger must learn of a change made outside it: a step of its life an operator took, or the recovery of
-- one of its members by a code the host issued in another Organization. The row is written in the transaction of the change and
-- delivered once into the Organization's ledger, by its id: the delivery records the entry and deletes the row in one
-- transaction bound to the Organization. It names a member of that Organization only by that Organization's member id.
CREATE TABLE kernel.org_notices (
    id uuid NOT NULL,
    organization_id uuid NOT NULL,
    kind text NOT NULL,
    target_kind text NOT NULL,
    target_id uuid NOT NULL,
    actor_kind text NOT NULL,
    actor_ref uuid,
    facts jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    tries integer NOT NULL DEFAULT 0,
    parked_at timestamptz,
    CONSTRAINT org_notices_pkey PRIMARY KEY (id),
    CONSTRAINT org_notices_tries_check CHECK (tries >= 0),
    CONSTRAINT org_notices_kind_check CHECK (kind IN ('orgs.organization.created', 'orgs.organization.suspended', 'orgs.organization.resumed', 'access.member.recovered', 'access.member.session_ended', 'access.owners.listed')),
    CONSTRAINT org_notices_target_kind_check CHECK (target_kind IN ('organization', 'member')),
    CONSTRAINT org_notices_actor_kind_check CHECK (actor_kind IN ('operator', 'system')),
    CONSTRAINT org_notices_actor_check CHECK (actor_kind = 'operator' AND actor_ref IS NOT NULL OR actor_kind = 'system' AND actor_ref IS NULL),
    CONSTRAINT org_notices_facts_check CHECK (jsonb_typeof(facts) = 'object' AND octet_length(facts::text) <= 2048)
);

CREATE INDEX org_notices_organization_id_idx ON kernel.org_notices (organization_id);
CREATE INDEX org_notices_waiting_idx ON kernel.org_notices (tries, id) WHERE parked_at IS NULL;

COMMENT ON TABLE kernel.org_notices IS 'class=operational; about=the entries an Organization ledger must receive for changes made outside it, until they are delivered';
COMMENT ON COLUMN kernel.org_notices.id IS 'class=operational';
COMMENT ON COLUMN kernel.org_notices.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.org_notices.kind IS 'class=operational';
COMMENT ON COLUMN kernel.org_notices.target_kind IS 'class=operational';
COMMENT ON COLUMN kernel.org_notices.target_id IS 'class=operational; note=the Organization, or a member by that Organization member id only';
COMMENT ON COLUMN kernel.org_notices.actor_kind IS 'class=operational';
COMMENT ON COLUMN kernel.org_notices.actor_ref IS 'class=operational; note=the operator who acted, as the trail names them';
COMMENT ON COLUMN kernel.org_notices.facts IS 'class=operational; note=ids, kinds and reasons from closed lists only';
COMMENT ON COLUMN kernel.org_notices.created_at IS 'class=operational; note=the time of the change';
COMMENT ON COLUMN kernel.org_notices.tries IS 'class=operational; note=the deliveries that failed';
COMMENT ON COLUMN kernel.org_notices.parked_at IS 'class=operational; note=set when the notice failed too often to be tried again, and kept until an operator acts';

-- A change to a person, a passkey or a membership is recorded: the database refuses it in a transaction marked as housekeeping.
CREATE TRIGGER people_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.people
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER person_passkeys_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.person_passkeys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER memberships_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.memberships
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
