-- API tokens: the credential of a program, not a person at a browser. A member makes a personal token for themselves; an Owner makes a
-- service account, a principal of its own that is no member, and tokens for it. A token is the text "lwp_" or "lws_", the Organization
-- and token ids, and a secret, written once; the row keeps only a sealed SHA-256 of the secret, as an invitation or a join code does,
-- so a copy of the table is no token and destroying the Organization's key makes every verifier useless. Every token has an end:
-- there is no token without an expiry. A token that is revoked, or whose holder is ended, is written to the feed in the same
-- transaction, which every server reads once a second to drop it from memory.

-- A service account of an Organization: a program that holds tokens. kind says whether it is a service or an agent (an agent's tokens
-- live a shorter time). Its role is the most its tokens can ever hold.
CREATE TABLE kernel.service_accounts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL,
    name text NOT NULL,
    role text NOT NULL,
    state text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    disabled_at timestamptz,
    CONSTRAINT service_accounts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT service_accounts_name_key UNIQUE (org_id, name),
    CONSTRAINT service_accounts_kind_check CHECK (kind IN ('service', 'agent')),
    CONSTRAINT service_accounts_name_check CHECK (name ~ '^[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT service_accounts_role_check CHECK (role IN ('viewer', 'reporter', 'developer', 'maintainer', 'billing', 'auditor')),
    CONSTRAINT service_accounts_state_check CHECK (state IN ('active', 'disabled'))
);

SELECT kernel.wall('kernel.service_accounts');

COMMENT ON TABLE kernel.service_accounts IS 'class=operational; about=the service accounts and agents of an Organization, the principals that hold API tokens and are no members';
COMMENT ON COLUMN kernel.service_accounts.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.service_accounts.id IS 'class=operational';
COMMENT ON COLUMN kernel.service_accounts.kind IS 'class=operational';
COMMENT ON COLUMN kernel.service_accounts.name IS 'class=operational; note=an address of lower-case letters, digits and dashes, chosen by the Organization for a program, never a person';
COMMENT ON COLUMN kernel.service_accounts.role IS 'class=operational; note=the built-in role that is the most a token of the account can hold';
COMMENT ON COLUMN kernel.service_accounts.state IS 'class=operational';
COMMENT ON COLUMN kernel.service_accounts.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.service_accounts.disabled_at IS 'class=operational';

-- An API token. holder_kind says whose it is: a member (a personal token, "lwp") or a service account ("lws"); holder_id is the member's
-- or the account's id, in the same Organization. role is the grant: the most the token may do, never more than its holder can. A token
-- ends at expires_at, or when it is revoked: revoke_reason says why. created_by_kind says who made it: a member, or the host.
CREATE TABLE kernel.tokens (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    holder_kind text NOT NULL,
    holder_id uuid NOT NULL,
    scheme text NOT NULL,
    name text NOT NULL,
    role text NOT NULL,
    verifier_sealed bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    revoke_reason text,
    created_by_kind text NOT NULL,
    created_by uuid,
    CONSTRAINT tokens_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT tokens_holder_kind_check CHECK (holder_kind IN ('member', 'service')),
    CONSTRAINT tokens_scheme_check CHECK (scheme IN ('lwp', 'lws')),
    CONSTRAINT tokens_scheme_holder_check CHECK ((scheme = 'lws') = (holder_kind = 'service')),
    CONSTRAINT tokens_name_check CHECK (length(name) BETWEEN 1 AND 60),
    CONSTRAINT tokens_expires_at_check CHECK (expires_at > created_at AND expires_at <= created_at + interval '366 days'),
    CONSTRAINT tokens_role_check CHECK (role IN ('viewer', 'reporter', 'developer', 'maintainer', 'owner', 'people_admin', 'billing', 'auditor')),
    CONSTRAINT tokens_service_role_check CHECK (scheme = 'lwp' OR role IN ('viewer', 'reporter', 'developer', 'maintainer', 'billing', 'auditor')),
    CONSTRAINT tokens_revoke_check CHECK ((revoked_at IS NULL) = (revoke_reason IS NULL) AND (revoke_reason IS NULL OR revoke_reason IN ('revoked', 'holder_disabled', 'replaced'))),
    CONSTRAINT tokens_created_by_kind_check CHECK (created_by_kind IN ('member', 'host')),
    CONSTRAINT tokens_created_by_check CHECK ((created_by_kind = 'member') = (created_by IS NOT NULL)),
    CONSTRAINT tokens_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX tokens_org_id_holder_kind_holder_id_id_idx ON kernel.tokens (org_id, holder_kind, holder_id, id);
CREATE INDEX tokens_org_id_expires_at_idx ON kernel.tokens (org_id, expires_at);

SELECT kernel.wall('kernel.tokens');

COMMENT ON TABLE kernel.tokens IS 'class=secret; about=the API tokens of an Organization, each held by a member or a service account';
COMMENT ON COLUMN kernel.tokens.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.id IS 'class=operational; note=the id the token text carries: a token is found by it, never by its secret';
COMMENT ON COLUMN kernel.tokens.holder_kind IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.holder_id IS 'class=operational; note=the id of a member or of a service account of the same Organization, which holder_kind says';
COMMENT ON COLUMN kernel.tokens.scheme IS 'class=operational; note=lwp for a token held by a member and lws for one held by a service account: the start of its text';
COMMENT ON COLUMN kernel.tokens.name IS 'class=operational; note=what the maker called the token, so they can tell it from their others';
COMMENT ON COLUMN kernel.tokens.role IS 'class=operational; note=the grant: the built-in role that is the most the token may do';
COMMENT ON COLUMN kernel.tokens.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of an API token; retention=row-lifetime; note=the SHA-256 of the secret, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN kernel.tokens.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.revoked_at IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.revoke_reason IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.created_by_kind IS 'class=operational';
COMMENT ON COLUMN kernel.tokens.created_by IS 'class=operational; note=the member who made the token, and none for a token the host made';

-- When a token was last used, and how often in the hour: bookkeeping of the kernel, apart from the token's recorded life, so a request
-- that only proves the token is alive records nothing.
CREATE TABLE kernel.token_use (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    used_at timestamptz NOT NULL,
    uses_hour int8 NOT NULL DEFAULT 0,
    hour_at timestamptz NOT NULL,
    last_addr_sealed bytea NOT NULL,
    CONSTRAINT token_use_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT token_use_id_fkey FOREIGN KEY (org_id, id) REFERENCES kernel.tokens (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT token_use_uses_hour_check CHECK (uses_hour >= 0),
    CONSTRAINT token_use_last_addr_sealed_check CHECK (octet_length(last_addr_sealed) >= 62 AND get_byte(last_addr_sealed, 0) = 1)
);

SELECT kernel.wall('kernel.token_use');

COMMENT ON TABLE kernel.token_use IS 'class=personal; about=when each API token was last used, how often in the current hour, and from where';
COMMENT ON COLUMN kernel.token_use.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.token_use.id IS 'class=operational; note=the id of the token';
COMMENT ON COLUMN kernel.token_use.used_at IS 'class=operational';
COMMENT ON COLUMN kernel.token_use.uses_hour IS 'class=operational';
COMMENT ON COLUMN kernel.token_use.hour_at IS 'class=operational';
COMMENT ON COLUMN kernel.token_use.last_addr_sealed IS 'class=personal; enc=sealed; purpose=showing where a token was last used; retention=row-lifetime; note=the network address the last request came from, sealed under the Organization key with the row id as the row';

-- What every server of the cell reads once a second, in the same snapshot as kernel.access_feed and kernel.person_feed: a token that
-- ended, or a holder whose tokens all ended. It holds ids only. Read by the id of the writing transaction.
CREATE TABLE kernel.token_feed (
    id uuid NOT NULL,
    txn_at timestamptz NOT NULL DEFAULT now(),
    txid int8 NOT NULL,
    kind text NOT NULL,
    organization_id uuid NOT NULL,
    token_id uuid,
    holder_id uuid,
    CONSTRAINT token_feed_pkey PRIMARY KEY (id),
    CONSTRAINT token_feed_kind_check CHECK (kind IN ('token_ended', 'holder_changed')),
    CONSTRAINT token_feed_target_check CHECK ((kind = 'token_ended') = (token_id IS NOT NULL) AND (kind = 'holder_changed') = (holder_id IS NOT NULL))
);

CREATE INDEX token_feed_txn_at_idx ON kernel.token_feed (txn_at);
CREATE INDEX token_feed_txid_idx ON kernel.token_feed (txid, id);

COMMENT ON TABLE kernel.token_feed IS 'class=operational; about=the API tokens and holders whose tokens ended, read by every server of the cell to drop them from memory';
COMMENT ON COLUMN kernel.token_feed.id IS 'class=operational';
COMMENT ON COLUMN kernel.token_feed.txn_at IS 'class=operational';
COMMENT ON COLUMN kernel.token_feed.txid IS 'class=operational';
COMMENT ON COLUMN kernel.token_feed.kind IS 'class=operational';
COMMENT ON COLUMN kernel.token_feed.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.token_feed.token_id IS 'class=operational';
COMMENT ON COLUMN kernel.token_feed.holder_id IS 'class=operational; note=the id of a member or of a service account, which is no person';
