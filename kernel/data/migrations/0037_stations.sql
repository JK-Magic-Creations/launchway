-- Stations: the program on the customer's side that connects outbound only, claims work, runs it and reports back. An Organization
-- keeps its Stations in pools. A person issues a one-time join code for a pool; a Station makes its own Ed25519 key pair, keeps the
-- private key, and exchanges the code and its public key for an identity of its own. Every later request carries a short-lived
-- token the Station signs with that key, so the server holds no secret that lets a Station in: only the public key, and the join
-- code as a sealed SHA-256 of its secret.
--
-- The work a Station claims is a station item: a generic queue of the kernel that module code fills in its unit of work, and that
-- a Station of the item's pool, whose labels cover the item's, claims with a lease and a fence, renews, finishes once or hands back.
-- A lease that ends makes the item claimable again under a larger fence, so every write of the old holder is refused.

-- A pool of an Organization's Stations: the unit work is queued for. The name is an address, like an Organization's slug.
CREATE TABLE kernel.station_pools (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT station_pools_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT station_pools_name_key UNIQUE (org_id, name),
    CONSTRAINT station_pools_name_check CHECK (length(name) BETWEEN 1 AND 40 AND name ~ '^[a-z][a-z0-9-]*$')
);

SELECT kernel.wall('kernel.station_pools');

COMMENT ON TABLE kernel.station_pools IS 'class=operational; about=the pools an Organization keeps its Stations in';
COMMENT ON COLUMN kernel.station_pools.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_pools.id IS 'class=operational';
COMMENT ON COLUMN kernel.station_pools.name IS 'class=operational; note=an address of lower-case letters, digits and dashes, like an Organization slug';
COMMENT ON COLUMN kernel.station_pools.created_at IS 'class=operational';

-- A one-time join code for a pool: the labels it gives the Stations that join with it, how many may still join with it, and until
-- when. Its secret is kept only as a sealed SHA-256, as an invitation's.
CREATE TABLE kernel.station_join_codes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pool_id uuid NOT NULL,
    verifier_sealed bytea NOT NULL,
    labels text[] NOT NULL,
    uses_left int4 NOT NULL,
    expires_at timestamptz NOT NULL,
    voided_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT station_join_codes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT station_join_codes_pool_id_fkey FOREIGN KEY (org_id, pool_id) REFERENCES kernel.station_pools (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT station_join_codes_uses_left_check CHECK (uses_left >= 0),
    CONSTRAINT station_join_codes_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX station_join_codes_org_id_pool_id_idx ON kernel.station_join_codes (org_id, pool_id);

SELECT kernel.wall('kernel.station_join_codes');

COMMENT ON TABLE kernel.station_join_codes IS 'class=secret; about=the one-time codes a Station joins a pool with';
COMMENT ON COLUMN kernel.station_join_codes.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_join_codes.id IS 'class=operational';
COMMENT ON COLUMN kernel.station_join_codes.pool_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_join_codes.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of a join code; retention=row-lifetime; note=the SHA-256 of the secret, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN kernel.station_join_codes.labels IS 'class=operational; note=capability labels of lower-case letters, digits, dots, dashes and equals signs, chosen by the Organization';
COMMENT ON COLUMN kernel.station_join_codes.uses_left IS 'class=operational';
COMMENT ON COLUMN kernel.station_join_codes.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.station_join_codes.voided_at IS 'class=operational';
COMMENT ON COLUMN kernel.station_join_codes.created_at IS 'class=operational';

-- A Station of a pool: its public key (Ed25519, 32 bytes) and the version of it, which grows with each rotation so a token signed
-- under an older key is refused; the labels it serves; and whether it was revoked. A revoked Station is refused on its next request.
CREATE TABLE kernel.stations (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pool_id uuid NOT NULL,
    join_code_id uuid NOT NULL,
    public_key bytea NOT NULL,
    key_version int4 NOT NULL DEFAULT 1,
    labels text[] NOT NULL,
    joined_at timestamptz NOT NULL DEFAULT now(),
    rotated_at timestamptz,
    revoked_at timestamptz,
    CONSTRAINT stations_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT stations_pool_id_fkey FOREIGN KEY (org_id, pool_id) REFERENCES kernel.station_pools (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT stations_public_key_check CHECK (octet_length(public_key) = 32),
    CONSTRAINT stations_key_version_check CHECK (key_version >= 1)
);

CREATE INDEX stations_org_id_pool_id_idx ON kernel.stations (org_id, pool_id, id);

SELECT kernel.wall('kernel.stations');

COMMENT ON TABLE kernel.stations IS 'class=operational; about=the Stations of an Organization and the public keys they sign their requests with';
COMMENT ON COLUMN kernel.stations.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.stations.id IS 'class=operational';
COMMENT ON COLUMN kernel.stations.pool_id IS 'class=operational';
COMMENT ON COLUMN kernel.stations.join_code_id IS 'class=operational; note=the join code the Station joined with';
COMMENT ON COLUMN kernel.stations.public_key IS 'class=operational; note=a public key: it proves a signature and lets nobody in';
COMMENT ON COLUMN kernel.stations.key_version IS 'class=operational';
COMMENT ON COLUMN kernel.stations.labels IS 'class=operational; note=capability labels of lower-case letters, digits, dots, dashes and equals signs, chosen by the Organization';
COMMENT ON COLUMN kernel.stations.joined_at IS 'class=operational';
COMMENT ON COLUMN kernel.stations.rotated_at IS 'class=operational';
COMMENT ON COLUMN kernel.stations.revoked_at IS 'class=operational';

-- When a Station was last seen, written at most once a period by its requests: bookkeeping of the kernel, apart from the Station's
-- recorded identity, so a request that only proves the Station is alive records nothing.
CREATE TABLE kernel.station_seen (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    seen_at timestamptz NOT NULL,
    CONSTRAINT station_seen_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT station_seen_id_fkey FOREIGN KEY (org_id, id) REFERENCES kernel.stations (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE
);

SELECT kernel.wall('kernel.station_seen');

COMMENT ON TABLE kernel.station_seen IS 'class=operational; about=when each Station of an Organization was last seen';
COMMENT ON COLUMN kernel.station_seen.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_seen.id IS 'class=operational; note=the id of the Station';
COMMENT ON COLUMN kernel.station_seen.seen_at IS 'class=operational';

-- The assertions of the claims of Stations that a server accepted, kept for the assertion's life and the clock skew after it, so that
-- a claim sent again to another server is refused there: the claim is the one request a replay would give something (the items,
-- with their fences), and every other write of a Station is fenced or idempotent. A row exists only for a claim. Its id is made
-- from the Station, the version of its key and the id the Station gave the assertion (a name-based UUID), so no assertion is kept, and
-- it names no row of another table: a Station that is gone leaves rows that expire and are removed.
CREATE TABLE kernel.station_claim_assertions (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT station_claim_assertions_pkey PRIMARY KEY (org_id, id)
);

-- The removal of expired assertions, oldest first.
CREATE INDEX station_claim_assertions_org_id_expires_at_idx ON kernel.station_claim_assertions (org_id, expires_at);

SELECT kernel.wall('kernel.station_claim_assertions');

COMMENT ON TABLE kernel.station_claim_assertions IS 'class=operational; about=the signed claims of Stations a server accepted, kept until they could no longer be accepted, to refuse one sent again';
COMMENT ON COLUMN kernel.station_claim_assertions.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_claim_assertions.id IS 'class=operational; note=a name-based id of the Station, its key version and the id the Station gave the assertion, never the assertion';
COMMENT ON COLUMN kernel.station_claim_assertions.expires_at IS 'class=operational; note=the end of the assertion plus the clock skew';

-- A station item: work queued for a pool, claimed by one Station at a time. States: queued (claimable from due_at), leased (held by
-- station_id under fence until lease_expires_at, and claimable again by another Station once due_at, which equals the lease's end,
-- has passed), succeeded and failed (finished once, by the holder named in station_id; kept until the sweep removes them). attempts counts the claims, less the ones
-- handed back; a lease that ends when attempts has reached max_attempts fails the item as lost instead of offering it again. The
-- item names what it is for only by a topic and a subject, the id of a row of the code that queued it, and its result is a code:
-- nothing an item holds is the customer's content.
CREATE TABLE kernel.station_items (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pool_id uuid NOT NULL,
    topic text NOT NULL,
    subject uuid NOT NULL,
    labels text[] NOT NULL,
    state text NOT NULL DEFAULT 'queued',
    due_at timestamptz NOT NULL,
    fence int8 NOT NULL DEFAULT 0,
    station_id uuid,
    lease_expires_at timestamptz,
    attempts int4 NOT NULL DEFAULT 0,
    max_attempts int4 NOT NULL,
    outcome text,
    result_code text,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    CONSTRAINT station_items_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT station_items_topic_check CHECK (length(topic) BETWEEN 1 AND 64 AND topic ~ '^[a-z][a-z0-9_.-]*$'),
    CONSTRAINT station_items_state_check CHECK (state IN ('queued', 'leased', 'succeeded', 'failed')),
    CONSTRAINT station_items_fence_check CHECK (fence >= 0),
    CONSTRAINT station_items_attempts_check CHECK (attempts >= 0 AND max_attempts >= 1),
    CONSTRAINT station_items_lease_check CHECK ((state = 'leased') = (lease_expires_at IS NOT NULL) AND (state <> 'leased' OR station_id IS NOT NULL) AND (state <> 'queued' OR station_id IS NULL)),
    CONSTRAINT station_items_outcome_check CHECK (outcome IN ('succeeded', 'failed', 'lost')),
    CONSTRAINT station_items_finished_check CHECK ((state IN ('succeeded', 'failed')) = (finished_at IS NOT NULL AND outcome IS NOT NULL)),
    CONSTRAINT station_items_result_code_check CHECK (length(result_code) BETWEEN 1 AND 64 AND result_code ~ '^[a-z][a-z0-9_.-]*$')
);

-- The claim: the items of one pool that are claimable, in the order they became so. One index serves queued items and leases that
-- ended alike, because due_at is the lease's end on a leased item.
CREATE INDEX station_items_org_id_pool_id_due_at_idx ON kernel.station_items (org_id, pool_id, due_at) WHERE state IN ('queued', 'leased');
-- The sweep of finished items, oldest first.
CREATE INDEX station_items_org_id_finished_at_idx ON kernel.station_items (org_id, finished_at) WHERE finished_at IS NOT NULL;

SELECT kernel.wall('kernel.station_items');

COMMENT ON TABLE kernel.station_items IS 'class=operational; about=the work queued for the Stations of an Organization and its claims';
COMMENT ON COLUMN kernel.station_items.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.id IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.pool_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.topic IS 'class=operational; note=what the work is, a code the code that queues the item declares';
COMMENT ON COLUMN kernel.station_items.subject IS 'class=operational; note=the id of a row of the code that queued the item';
COMMENT ON COLUMN kernel.station_items.labels IS 'class=operational; note=the capability labels a Station must have to claim the item';
COMMENT ON COLUMN kernel.station_items.state IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.due_at IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.fence IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.station_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.lease_expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.attempts IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.max_attempts IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.outcome IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.result_code IS 'class=operational; note=a machine code the Station reports, never text it read';
COMMENT ON COLUMN kernel.station_items.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.station_items.finished_at IS 'class=operational';
