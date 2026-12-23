-- Delegations: a person's word that one API token may decide in their name. It is made with a passkey, names one token (never an
-- account), says what it covers and ends by itself. What it lends is what its maker may do at the moment of each use: nothing of the
-- maker's rights is copied here. Every decision made by one is a row of delegation_uses, written in the transaction of the decision.
CREATE TABLE kernel.delegations (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    token_id uuid NOT NULL,
    maker_id uuid NOT NULL,
    is_everything boolean NOT NULL,
    areas text[] NOT NULL,
    secrets jsonb NOT NULL DEFAULT '[]',
    allow_irreversible boolean NOT NULL DEFAULT false,
    allow_mcp boolean NOT NULL DEFAULT false,
    networks jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    ended_at timestamptz,
    ended_by uuid,
    CONSTRAINT delegations_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT delegations_scope_check CHECK (is_everything = (areas = '{}')),
    CONSTRAINT delegations_areas_check CHECK (areas <@ ARRAY['secrets', 'stations']::text[]),
    CONSTRAINT delegations_secrets_named_check CHECK (NOT (is_everything OR 'secrets' = ANY (areas)) OR secrets <> '[]'),
    -- A named secret is one secret.
    CONSTRAINT delegations_secrets_star_check CHECK (secrets::text NOT LIKE '%*%'),
    CONSTRAINT delegations_secrets_check CHECK (jsonb_typeof(secrets) = 'array' AND jsonb_array_length(secrets) <= 100),
    CONSTRAINT delegations_networks_check CHECK (jsonb_typeof(networks) = 'array' AND jsonb_array_length(networks) <= 32),
    CONSTRAINT delegations_expires_at_check CHECK (expires_at > created_at AND expires_at <= created_at + interval '90 days'),
    CONSTRAINT delegations_ended_check CHECK ((ended_at IS NULL) = (ended_by IS NULL))
);

-- One live delegation for a token: making another ends the one before.
CREATE UNIQUE INDEX delegations_org_id_token_id_live_key ON kernel.delegations (org_id, token_id) WHERE ended_at IS NULL;
CREATE INDEX delegations_org_id_maker_id_id_idx ON kernel.delegations (org_id, maker_id, id);

SELECT kernel.wall('kernel.delegations');

COMMENT ON TABLE kernel.delegations IS 'class=operational; about=the delegations of an Organization, each letting one API token make decisions in the name of the member who made it';
COMMENT ON COLUMN kernel.delegations.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.delegations.id IS 'class=operational';
COMMENT ON COLUMN kernel.delegations.token_id IS 'class=operational; note=the one API token that may use it';
COMMENT ON COLUMN kernel.delegations.maker_id IS 'class=operational; note=the member who made it, a random id, whose present rights it lends';
COMMENT ON COLUMN kernel.delegations.is_everything IS 'class=operational; note=whether it covers every operation a delegation may stand in for, or only its areas';
COMMENT ON COLUMN kernel.delegations.areas IS 'class=operational';
COMMENT ON COLUMN kernel.delegations.secrets IS 'class=operational; note=the only stores and keys a decision made by it may name: names, never a value';
COMMENT ON COLUMN kernel.delegations.allow_irreversible IS 'class=operational; note=whether it may be used for what cannot be undone';
COMMENT ON COLUMN kernel.delegations.allow_mcp IS 'class=operational; note=whether it may be used through the tools endpoint';
COMMENT ON COLUMN kernel.delegations.networks IS 'class=operational; note=the address ranges it may be used from, none for anywhere';
COMMENT ON COLUMN kernel.delegations.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.delegations.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.delegations.ended_at IS 'class=operational';
COMMENT ON COLUMN kernel.delegations.ended_by IS 'class=operational';

CREATE TABLE kernel.delegation_uses (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    delegation_id uuid NOT NULL,
    operation text NOT NULL,
    request_ref text NOT NULL,
    used_at timestamptz NOT NULL,
    CONSTRAINT delegation_uses_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT delegation_uses_operation_check CHECK (length(operation) BETWEEN 1 AND 100),
    CONSTRAINT delegation_uses_request_ref_check CHECK (length(request_ref) <= 100)
);

CREATE INDEX delegation_uses_org_id_delegation_id_used_at_idx ON kernel.delegation_uses (org_id, delegation_id, used_at);

SELECT kernel.wall('kernel.delegation_uses');

COMMENT ON TABLE kernel.delegation_uses IS 'class=operational; about=each decision that was made by a delegation, written with the decision';
COMMENT ON COLUMN kernel.delegation_uses.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.delegation_uses.id IS 'class=operational';
COMMENT ON COLUMN kernel.delegation_uses.delegation_id IS 'class=operational';
COMMENT ON COLUMN kernel.delegation_uses.operation IS 'class=operational; note=the operation of the contract';
COMMENT ON COLUMN kernel.delegation_uses.request_ref IS 'class=operational; note=the request, which the ledger entries of what was done also carry';
COMMENT ON COLUMN kernel.delegation_uses.used_at IS 'class=operational';

-- A join code made by a delegation says so, and ends with it.
ALTER TABLE kernel.station_join_codes ADD COLUMN delegation_id uuid;
COMMENT ON COLUMN kernel.station_join_codes.delegation_id IS 'class=operational; note=the delegation the code was made by, when it was';

-- An entry of an act made by a delegation names it, beside the member it was made for (on_behalf_ref).
ALTER TABLE kernel.record_entries ADD COLUMN delegation_ref uuid;
COMMENT ON COLUMN kernel.record_entries.delegation_ref IS 'class=operational; note=the delegation the act was made by, when it was';
