-- Blob storage: what the blob part (kernel/blob) keeps about the bytes it holds. The bytes are in a store (a filesystem or an
-- S3-compatible object store) under a key the blob part makes from the Organization, the kind and an id it generates; these
-- tables are what says which Organization owns which object, what is being uploaded, who refers to what, and how much each
-- Organization uses. Every table is walled, so a row of one Organization is invisible to another; every table starts its key
-- with org_id. docs/blob.md has the whole picture.
--
-- Nothing a request does updates a row that other requests of the Organization also update: a request inserts a row (an
-- upload session, a part, a reference, a candidate for collection, a change of the usage), or changes a row of its own (the
-- session it is working on). The slices of the quota are the one row a request takes with FOR UPDATE, always SKIP LOCKED, so a
-- request that finds one held takes another.

-- content_digest is the SHA-256 of the plaintext content, beside digest (that of the stored bytes). Its state says where it comes
-- from: verified (this part computed it from the bytes it received, or the verifier job read the object and found it right),
-- asserted (the uploader declared it and nothing has checked it yet; a client-sealed object can only ever be asserted here, since
-- this part never has its key), mismatch (the verifier read the object and the content is not the one declared: the object is
-- quarantined, never deleted by a job) or none.
--
-- Where the content of a kind goes for an Organization, and what may be done with it there. One row for each kind that has
-- a placement; a kind with none is refused (every declared kind requires a placement).
--   store            the store new content of the kind is written to
--   allowed_stores   the stores the Organization's policy allows (store is one of them)
--   allowed_regions  the regions it allows; none listed means any
--   retention_days   how long a committed object is kept at least; zero means no minimum
--   lifetime_days    how long an object lives before it is deleted by itself (from its making, or for a kind that says so from its last
--                    use); zero means until it is deleted; empty means the default of the kind
--   undo_ms     how long a deleted object can be taken back before its bytes are removed; empty means the default of the kind
--   seal_mode        who encrypts: hosted (this part does) or client (the uploader does)
--   generation       grows with every change, so two changes of the policy cannot overwrite each other
CREATE TABLE kernel.blob_placements (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    store text NOT NULL,
    allowed_stores text[] NOT NULL,
    allowed_regions text[] NOT NULL,
    retention_days int4 NOT NULL,
    lifetime_days int4,
    undo_ms bigint,
    seal_mode text NOT NULL,
    generation int8 NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_placements_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_placements_org_id_kind_name_key UNIQUE (org_id, kind_name),
    CONSTRAINT blob_placements_kind_name_check CHECK (length(kind_name) BETWEEN 1 AND 32),
    CONSTRAINT blob_placements_store_check CHECK (length(store) BETWEEN 1 AND 64),
    CONSTRAINT blob_placements_retention_days_check CHECK (retention_days BETWEEN 0 AND 36500),
    CONSTRAINT blob_placements_lifetime_days_check CHECK (lifetime_days IS NULL OR lifetime_days BETWEEN 0 AND 36500),
    CONSTRAINT blob_placements_undo_ms_check CHECK (undo_ms IS NULL OR undo_ms BETWEEN 60000 AND 31536000000),
    CONSTRAINT blob_placements_seal_mode_check CHECK (seal_mode IN ('hosted', 'client')),
    CONSTRAINT blob_placements_generation_check CHECK (generation >= 1)
);

SELECT kernel.wall('kernel.blob_placements');

-- A committed object: the metadata of bytes that are in a store. It exists if and only if the transaction that committed the
-- upload committed, so an object is never visible without its bytes. Never updated but for its life:
--   live         readable (while some record refers to it)
--   tombstoned   deleted: no longer readable; the bytes are removed by a job some time later
--   removing     a job is removing the bytes now (a reference that was made at the last moment makes the job give it back)
-- digest is the SHA-256 of the stored bytes when the object was written in one piece (digest_alg sha256), and the root of the
-- digests of its parts when it was written in several (sha256-parts), see docs/blob.md. size is the stored bytes (the sealed
-- stream), plain_size the content's. A cache object names where its content comes from, an object of this Organization or a
-- note naming an outside source of truth, and is never the only copy of anything.
CREATE TABLE kernel.blob_objects (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    state text NOT NULL DEFAULT 'live',
    store text NOT NULL,
    store_key text NOT NULL,
    size bigint NOT NULL,
    plain_size bigint NOT NULL,
    digest bytea NOT NULL,
    digest_alg text NOT NULL,
    part_size bigint NOT NULL,
    part_count int4 NOT NULL,
    seal_mode text NOT NULL,
    envelope bytea,
    content_digest bytea,
    content_digest_state text NOT NULL DEFAULT 'none',
    is_cache bool NOT NULL DEFAULT false,
    source_object_id uuid,
    source_note text,
    retention_ends_at timestamptz,
    content_scope text NOT NULL DEFAULT '',
    last_used_at timestamptz,
    expires_at timestamptz,
    quarantined_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    tombstoned_at timestamptz,
    remove_at timestamptz,
    CONSTRAINT blob_objects_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_objects_kind_name_check CHECK (length(kind_name) BETWEEN 1 AND 32),
    CONSTRAINT blob_objects_state_check CHECK (state IN ('live', 'tombstoned', 'removing')),
    CONSTRAINT blob_objects_store_check CHECK (length(store) BETWEEN 1 AND 64),
    CONSTRAINT blob_objects_store_key_check CHECK (length(store_key) BETWEEN 1 AND 512),
    CONSTRAINT blob_objects_size_check CHECK (size >= 0 AND plain_size >= 0),
    CONSTRAINT blob_objects_digest_check CHECK (octet_length(digest) = 32),
    CONSTRAINT blob_objects_digest_alg_check CHECK (digest_alg IN ('sha256', 'sha256-parts')),
    CONSTRAINT blob_objects_parts_check CHECK (part_count >= 1 AND part_size >= 0 AND (part_count = 1 OR part_size > 0)),
    CONSTRAINT blob_objects_seal_mode_check CHECK (seal_mode IN ('none', 'hosted', 'client')),
    CONSTRAINT blob_objects_envelope_check CHECK (envelope IS NULL OR octet_length(envelope) <= 4096),
    CONSTRAINT blob_objects_content_digest_check CHECK ((content_digest_state = 'none') = (content_digest IS NULL) AND (content_digest IS NULL OR octet_length(content_digest) = 32)),
    CONSTRAINT blob_objects_content_digest_state_check CHECK (content_digest_state IN ('none', 'asserted', 'verified', 'mismatch')),
    CONSTRAINT blob_objects_quarantine_check CHECK ((content_digest_state = 'mismatch') = (quarantined_at IS NOT NULL)),
    CONSTRAINT blob_objects_content_scope_check CHECK (length(content_scope) <= 100),
    CONSTRAINT blob_objects_remove_at_check CHECK ((tombstoned_at IS NULL) = (remove_at IS NULL)),
    CONSTRAINT blob_objects_sealed_check CHECK ((seal_mode = 'none') = (envelope IS NULL)),
    CONSTRAINT blob_objects_cache_check CHECK (NOT is_cache OR source_object_id IS NOT NULL OR source_note IS NOT NULL),
    CONSTRAINT blob_objects_source_note_check CHECK (source_note IS NULL OR length(source_note) BETWEEN 1 AND 200),
    CONSTRAINT blob_objects_tombstone_check CHECK ((state = 'live') = (tombstoned_at IS NULL))
);

-- The objects of a kind of an Organization, in the order they were made: one page of a listing, no filter, no sort.
CREATE INDEX blob_objects_org_id_kind_name_id_idx ON kernel.blob_objects (org_id, kind_name, id) WHERE state = 'live';
-- Whether any live object of a kind is in a store (a store cannot leave a policy while it holds content).
CREATE INDEX blob_objects_org_id_kind_name_store_idx ON kernel.blob_objects (org_id, kind_name, store) WHERE state = 'live';
-- The cache objects made from an object (whether any are live, when it is deleted).
CREATE INDEX blob_objects_org_id_source_object_id_idx ON kernel.blob_objects (org_id, source_object_id, id) WHERE source_object_id IS NOT NULL AND state = 'live';
-- The objects whose bytes are waiting to be removed, oldest first.
CREATE INDEX blob_objects_org_id_remove_at_idx ON kernel.blob_objects (org_id, remove_at, id) WHERE state <> 'live';
-- The objects whose lifetime is over, the oldest first.
CREATE INDEX blob_objects_org_id_expires_at_idx ON kernel.blob_objects (org_id, expires_at, id) WHERE state = 'live' AND expires_at IS NOT NULL;
-- The objects whose plaintext digest was asserted and not yet checked.
CREATE INDEX blob_objects_org_id_asserted_idx ON kernel.blob_objects (org_id, id) WHERE state = 'live' AND content_digest_state = 'asserted' AND seal_mode <> 'client';
-- An object of the same content in the same scope of the same Organization: a lookup always names both.
CREATE INDEX blob_objects_org_id_content_scope_digest_idx ON kernel.blob_objects (org_id, content_scope, content_digest, id) WHERE state = 'live' AND content_digest_state = 'verified';

SELECT kernel.wall('kernel.blob_objects');

-- A record that refers to an object: the owner of the object, by kind of record and id. An object is readable while it has a
-- reference and is collected when it has none (and no hold, and its retention has passed). The reference is made in the
-- transaction of the record that makes it, so the record and the link are one commit.
CREATE TABLE kernel.blob_refs (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    object_id uuid NOT NULL,
    holder_name text NOT NULL,
    holder_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_refs_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_refs_org_id_object_id_holder_kind_holder_id_key UNIQUE (org_id, object_id, holder_name, holder_id),
    CONSTRAINT blob_refs_holder_kind_check CHECK (length(holder_name) BETWEEN 1 AND 64)
);

-- What a record refers to.
CREATE INDEX blob_refs_org_id_holder_kind_holder_id_idx ON kernel.blob_refs (org_id, holder_name, holder_id);

SELECT kernel.wall('kernel.blob_refs');

-- An object that may have lost its last reference: put here by whoever released a reference or a hold, in the same
-- transaction, and taken by the job that collects, a batch at a time, in the order of due_at. A candidate costs nothing until
-- it is due; a job looks at it, finds the object still referenced or held or retained (then the candidate goes, or waits for
-- the retention to end) or tombstones it.
CREATE TABLE kernel.blob_candidates (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    object_id uuid NOT NULL,
    due_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_candidates_pkey PRIMARY KEY (org_id, id)
);

CREATE INDEX blob_candidates_org_id_due_at_idx ON kernel.blob_candidates (org_id, due_at, id);

SELECT kernel.wall('kernel.blob_candidates');

-- A hold on an object: while one is active (released_at is empty) the object is not deleted, whoever lets go of it. A hold has a
-- key of its own, so two cases that hold the same object do not release each other's. Two kinds of holder: the customer (placed
-- and lifted by the Organization) and the platform (placed and lifted only through the admin door; a platform hold on no object,
-- the zero object id, suspends the whole Organization: it can be read and nothing can be written).
CREATE TABLE kernel.blob_holds (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    object_id uuid NOT NULL,
    hold_key text NOT NULL,
    holder_kind text NOT NULL DEFAULT 'customer',
    reason text NOT NULL,
    placed_at timestamptz NOT NULL DEFAULT now(),
    released_at timestamptz,
    CONSTRAINT blob_holds_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_holds_hold_key_check CHECK (length(hold_key) BETWEEN 1 AND 100),
    CONSTRAINT blob_holds_holder_kind_check CHECK (holder_kind IN ('customer', 'platform')),
    CONSTRAINT blob_holds_reason_check CHECK (length(reason) <= 200)
);

-- One active hold of a key on an object; and the holds of an object.
CREATE UNIQUE INDEX blob_holds_org_id_object_id_hold_key_key ON kernel.blob_holds (org_id, object_id, hold_key) WHERE released_at IS NULL;
CREATE INDEX blob_holds_org_id_object_id_idx ON kernel.blob_holds (org_id, object_id, id);
CREATE INDEX blob_holds_org_id_active_idx ON kernel.blob_holds (org_id, id) WHERE released_at IS NULL;
-- Whether the Organization is suspended: a platform hold is active.
CREATE INDEX blob_holds_org_id_platform_idx ON kernel.blob_holds (org_id, id) WHERE released_at IS NULL AND holder_kind = 'platform';

SELECT kernel.wall('kernel.blob_holds');

-- An upload session: one object being uploaded (the object will have the session's id), from its creation to its commit. It is invisible to everything but the upload,
-- and holds a reservation of the Organization's quota until it ends. States:
--   open        parts may be uploaded and the session committed, until expires_at
--   committed   the object exists (object_id); the row stays until expires_at so a retry of the commit finds the object
--   closing     someone (the uploader, or the job after expires_at) claimed it to abandon it; the store is being cleaned
--   closed      cleaned: the upload and its bytes are gone and the reservation is returned
-- Only one of commit and close can win the row: both are an UPDATE that wants the state open.
-- The reservation is stored as parallel arrays: the slices of the quota the bytes were taken from and how much from each.
CREATE TABLE kernel.blob_sessions (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    state text NOT NULL DEFAULT 'open',
    store text NOT NULL,
    store_key text NOT NULL,
    upload_token text,
    is_multipart bool NOT NULL,
    size bigint NOT NULL,
    plain_size bigint NOT NULL,
    part_size bigint NOT NULL,
    part_count int4 NOT NULL,
    seal_mode text NOT NULL,
    envelope bytea,
    content_digest bytea,
    content_digest_state text NOT NULL DEFAULT 'none',
    is_cache bool NOT NULL DEFAULT false,
    source_object_id uuid,
    source_note text,
    holder_name text NOT NULL,
    holder_id uuid NOT NULL,
    retention_days int4 NOT NULL,
    lifetime_days int4 NOT NULL DEFAULT 0,
    content_scope text NOT NULL DEFAULT '',
    slices int2[] NOT NULL,
    slice_bytes bigint[] NOT NULL,
    slice_objects bigint[] NOT NULL,
    closed_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    finished_at timestamptz,
    CONSTRAINT blob_sessions_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_sessions_kind_name_check CHECK (length(kind_name) BETWEEN 1 AND 32),
    CONSTRAINT blob_sessions_state_check CHECK (state IN ('open', 'committed', 'closing', 'closed')),
    CONSTRAINT blob_sessions_store_check CHECK (length(store) BETWEEN 1 AND 64),
    CONSTRAINT blob_sessions_store_key_check CHECK (length(store_key) BETWEEN 1 AND 512),
    CONSTRAINT blob_sessions_size_check CHECK (size >= 0 AND plain_size >= 0 AND part_size >= 0 AND part_count BETWEEN 1 AND 10000),
    CONSTRAINT blob_sessions_seal_mode_check CHECK (seal_mode IN ('none', 'hosted', 'client')),
    CONSTRAINT blob_sessions_envelope_check CHECK (envelope IS NULL OR octet_length(envelope) <= 4096),
    CONSTRAINT blob_sessions_content_digest_check CHECK ((content_digest_state = 'none') = (content_digest IS NULL) AND (content_digest IS NULL OR octet_length(content_digest) = 32)),
    CONSTRAINT blob_sessions_content_digest_state_check CHECK (content_digest_state IN ('none', 'asserted', 'verified')),
    CONSTRAINT blob_sessions_holder_kind_check CHECK (length(holder_name) BETWEEN 1 AND 64),
    CONSTRAINT blob_sessions_closed_reason_check CHECK (closed_reason IS NULL OR closed_reason IN ('aborted', 'expired')),
    CONSTRAINT blob_sessions_retention_days_check CHECK (retention_days BETWEEN 0 AND 36500),
    CONSTRAINT blob_sessions_lifetime_days_check CHECK (lifetime_days BETWEEN 0 AND 36500),
    CONSTRAINT blob_sessions_content_scope_check CHECK (length(content_scope) <= 100)
);

-- The sessions whose time is up, oldest first, whatever their state: the job that ends sessions takes a batch of them.
CREATE INDEX blob_sessions_org_id_kind_name_store_idx ON kernel.blob_sessions (org_id, kind_name, store) WHERE state IN ('open', 'closing');
CREATE INDEX blob_sessions_org_id_expires_at_idx ON kernel.blob_sessions (org_id, expires_at, id);

SELECT kernel.wall('kernel.blob_sessions');

-- A part of an upload: its size, the SHA-256 of its bytes (checked when it arrived) and the ETag the store gave it. Kept until
-- the session row goes.
CREATE TABLE kernel.blob_parts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    session_id uuid NOT NULL,
    part_number int4 NOT NULL,
    size bigint NOT NULL,
    digest bytea NOT NULL,
    etag text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_parts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_parts_org_id_session_id_part_number_key UNIQUE (org_id, session_id, part_number),
    CONSTRAINT blob_parts_part_number_check CHECK (part_number BETWEEN 1 AND 10000),
    CONSTRAINT blob_parts_size_check CHECK (size >= 0),
    CONSTRAINT blob_parts_digest_check CHECK (octet_length(digest) = 32),
    CONSTRAINT blob_parts_etag_check CHECK (length(etag) BETWEEN 1 AND 200)
);

SELECT kernel.wall('kernel.blob_parts');

-- The quota of an Organization, as slices. What an Organization may still take is split over a few rows (the slices), and a
-- request that wants some takes it from a slice it can lock without waiting: the sum of the slices is never more than what is
-- left of the limit, so the limit cannot be passed by requests that run side by side, and no request waits for another.
-- free_bytes and free_objects are what the slice has left to give; nothing in it is ever negative.
CREATE TABLE kernel.blob_quota_slices (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    slice int2 NOT NULL,
    free_bytes bigint NOT NULL,
    free_objects bigint NOT NULL,
    CONSTRAINT blob_quota_slices_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_quota_slices_org_id_slice_key UNIQUE (org_id, slice),
    CONSTRAINT blob_quota_slices_slice_check CHECK (slice >= 0 AND slice < 16),
    CONSTRAINT blob_quota_slices_free_check CHECK (free_bytes >= 0 AND free_objects >= 0)
);

SELECT kernel.wall('kernel.blob_quota_slices');

-- What the Organization has used (in committed objects, tombstoned ones included until their bytes are gone) and what is held
-- by uploads in progress. Only the fold writes it, from the changes below: no request does.
CREATE TABLE kernel.blob_quota_totals (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    used_bytes bigint NOT NULL,
    used_objects bigint NOT NULL,
    held_bytes bigint NOT NULL,
    held_objects bigint NOT NULL,
    erasing_at timestamptz,
    erase_due_at timestamptz,
    limits_synced_at timestamptz,
    CONSTRAINT blob_quota_totals_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_quota_totals_org_id_key UNIQUE (org_id)
);

SELECT kernel.wall('kernel.blob_quota_totals');

-- A change of the quota, written by the request that made it (a commit, an abandoned upload, a removed object) and folded into
-- the totals and the slices by a job, a batch at a time. A request never updates a total or credits a slice itself, so
-- nothing waits for anything; what a change gives back to the slices is available to new uploads once folded, at most a fold
-- later, and never sooner than it was released.
CREATE TABLE kernel.blob_quota_changes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    slice int2 NOT NULL,
    d_free_bytes bigint NOT NULL,
    d_free_objects bigint NOT NULL,
    d_used_bytes bigint NOT NULL,
    d_used_objects bigint NOT NULL,
    d_held_bytes bigint NOT NULL,
    d_held_objects bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_quota_changes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_quota_changes_slice_check CHECK (slice >= 0 AND slice < 16)
);

SELECT kernel.wall('kernel.blob_quota_changes');
CREATE INDEX blob_quota_changes_org_id_created_at_idx ON kernel.blob_quota_changes (org_id, created_at, id);
