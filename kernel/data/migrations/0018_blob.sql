-- Blob storage: what the blob part (kernel/blob) keeps about the bytes it holds. The bytes are in a store (a filesystem or an
-- S3-compatible object store) under a key made of the Organization, the kind and an id the part generates; these tables say which
-- Organization owns which object, what is being uploaded, who refers to what and how much each Organization uses. Every table is
-- behind the wall and keyed by the Organization first.
--
-- What is kept about an object is operational: ids, sizes, times, states, the store and its key, the kind, the checksum of the stored
-- bytes (the ciphertext of a sealed object). Nothing a customer names is kept: no file name, no content type, no free text. The one
-- value derived from the content itself, the SHA-256 of the plaintext, is sealed under the Organization's key, with a blind index
-- beside it for finding the same content again within one scope.
--
-- Nothing a request does updates a row that other requests of the Organization also update: a request inserts a row (a session, a
-- part, a reference, a candidate, a change of the usage) or changes a row of its own (its session). The slices of the quota are the
-- one row a request takes with FOR UPDATE, always SKIP LOCKED, so a request that finds one held takes another.

-- Where the content of a kind goes for an Organization, and what may be done with it there: the store new content is written to,
-- the stores and regions the Organization's policy allows, the retention (zero: no minimum), the lifetime and undo window (empty:
-- the kind's default), who seals (hosted: this part; client: the uploader), and a generation that grows with every change, so two
-- changes cannot overwrite each other.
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

COMMENT ON TABLE kernel.blob_placements IS 'class=operational; about=where each kind of content of an Organization is stored and the policy that applies to it';
COMMENT ON COLUMN kernel.blob_placements.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.kind_name IS 'class=operational; note=a kind the part declares in code';
COMMENT ON COLUMN kernel.blob_placements.store IS 'class=operational; note=the id of a store the operator registered';
COMMENT ON COLUMN kernel.blob_placements.allowed_stores IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.allowed_regions IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.retention_days IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.lifetime_days IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.undo_ms IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.seal_mode IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.generation IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_placements.updated_at IS 'class=operational';

-- A committed object: the metadata of bytes that are in a store. It exists if and only if the transaction that committed the upload
-- committed. Its life: live (readable), tombstoned (deleted, unreadable, its bytes removed after the undo window), removing (a job
-- is removing the bytes). checksum is the SHA-256 of the stored bytes in one piece (sha256) or the root of the digests of its parts
-- (sha256-parts); size is the stored bytes, plain_size the content's. key_version is the version of the Organization's data key a
-- hosted-sealed object's key is derived from. The SHA-256 of the plaintext is sealed (content_digest_sealed); content_check says where
-- it comes from (verified: computed by this part or checked by the verifier; asserted: declared by the uploader; mismatch: checked and wrong,
-- the object is set apart), and content_digest_bidx finds the same content within one scope (content_scope, the repository the
-- caller can read) once it is verified. A cache object names the object it was made from, or none when its source is outside the
-- platform, and is never the only copy of anything.
CREATE TABLE kernel.blob_objects (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    state text NOT NULL DEFAULT 'live',
    store text NOT NULL,
    store_key text NOT NULL,
    size bigint NOT NULL,
    plain_size bigint NOT NULL,
    checksum bytea NOT NULL,
    checksum_alg text NOT NULL,
    part_size bigint NOT NULL,
    part_count int4 NOT NULL,
    seal_mode text NOT NULL,
    key_version int4,
    content_digest_sealed bytea,
    content_digest_bidx bytea,
    content_check text NOT NULL DEFAULT 'none',
    content_scope uuid,
    is_cache bool NOT NULL DEFAULT false,
    source_object_id uuid,
    retention_ends_at timestamptz,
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
    CONSTRAINT blob_objects_checksum_check CHECK (octet_length(checksum) = 32),
    CONSTRAINT blob_objects_checksum_alg_check CHECK (checksum_alg IN ('sha256', 'sha256-parts')),
    CONSTRAINT blob_objects_parts_check CHECK (part_count >= 1 AND part_size >= 0 AND (part_count = 1 OR part_size > 0)),
    CONSTRAINT blob_objects_seal_mode_check CHECK (seal_mode IN ('none', 'hosted', 'client')),
    CONSTRAINT blob_objects_key_version_check CHECK ((seal_mode = 'hosted') = (key_version IS NOT NULL) AND (key_version IS NULL OR key_version >= 1)),
    CONSTRAINT blob_objects_content_digest_sealed_check CHECK (octet_length(content_digest_sealed) >= 62 AND get_byte(content_digest_sealed, 0) = 1),
    CONSTRAINT blob_objects_content_check_check CHECK (content_check IN ('none', 'asserted', 'verified', 'mismatch')),
    CONSTRAINT blob_objects_content_digest_check CHECK ((content_check = 'none') = (content_digest_sealed IS NULL)),
    CONSTRAINT blob_objects_content_digest_bidx_check CHECK (content_digest_bidx IS NULL OR (octet_length(content_digest_bidx) = 33 AND content_digest_sealed IS NOT NULL AND content_scope IS NOT NULL)),
    CONSTRAINT blob_objects_quarantine_check CHECK ((content_check = 'mismatch') = (quarantined_at IS NOT NULL)),
    CONSTRAINT blob_objects_remove_at_check CHECK ((tombstoned_at IS NULL) = (remove_at IS NULL)),
    CONSTRAINT blob_objects_cache_check CHECK (is_cache OR source_object_id IS NULL),
    CONSTRAINT blob_objects_tombstone_check CHECK ((state = 'live') = (tombstoned_at IS NULL))
);

-- The objects of a kind of an Organization, in the order they were made: one page of a listing.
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
CREATE INDEX blob_objects_org_id_asserted_idx ON kernel.blob_objects (org_id, id) WHERE state = 'live' AND content_check = 'asserted' AND seal_mode <> 'client';
-- An object of the same content in the same scope of the same Organization: a lookup always names both, by the blind index.
CREATE INDEX blob_objects_org_id_content_scope_bidx_idx ON kernel.blob_objects (org_id, content_scope, content_digest_bidx, id) WHERE state = 'live' AND content_check = 'verified' AND content_scope IS NOT NULL;

SELECT kernel.wall('kernel.blob_objects');

COMMENT ON TABLE kernel.blob_objects IS 'class=customer-content; about=the objects whose bytes are in a store: where they are, their sizes and checksums, and their life';
COMMENT ON COLUMN kernel.blob_objects.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.kind_name IS 'class=operational; note=a kind the part declares in code';
COMMENT ON COLUMN kernel.blob_objects.state IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.store IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.store_key IS 'class=operational; note=made of the Organization, the kind and the generated id only';
COMMENT ON COLUMN kernel.blob_objects.size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.plain_size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.checksum IS 'class=operational; note=the SHA-256 of the stored bytes, which for a sealed object are ciphertext';
COMMENT ON COLUMN kernel.blob_objects.checksum_alg IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.part_size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.part_count IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.seal_mode IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.key_version IS 'class=operational; note=the version of the Organization data key, never a key';
COMMENT ON COLUMN kernel.blob_objects.content_digest_sealed IS 'class=customer-content; enc=sealed; purpose=checking that the stored bytes are the content that was uploaded; retention=row-lifetime; note=the SHA-256 of the plaintext, which tells whether the content equals a known file';
COMMENT ON COLUMN kernel.blob_objects.content_digest_bidx IS 'class=customer-content; enc=blind; blind_of=content_digest_sealed; purpose=finding the same content again within one scope of the Organization; retention=row-lifetime';
COMMENT ON COLUMN kernel.blob_objects.content_check IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.content_scope IS 'class=operational; note=the id of the repository the content belongs to, never a name';
COMMENT ON COLUMN kernel.blob_objects.is_cache IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.source_object_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.retention_ends_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.last_used_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.quarantined_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.tombstoned_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_objects.remove_at IS 'class=operational';

-- A record that refers to an object: the kind of record (a name from the code of the part that holds it) and its id. An object is
-- readable while it has a reference and is collected when it has none, no hold, and its retention has passed. The reference is made
-- in the transaction of the record that makes it.
CREATE TABLE kernel.blob_refs (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    object_id uuid NOT NULL,
    holder_name text NOT NULL,
    holder_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_refs_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_refs_org_id_object_id_holder_name_holder_id_key UNIQUE (org_id, object_id, holder_name, holder_id),
    CONSTRAINT blob_refs_holder_name_check CHECK (length(holder_name) BETWEEN 1 AND 64 AND holder_name ~ '^[a-z][a-z0-9_.-]*$')
);

CREATE INDEX blob_refs_org_id_holder_name_holder_id_idx ON kernel.blob_refs (org_id, holder_name, holder_id);

SELECT kernel.wall('kernel.blob_refs');

COMMENT ON TABLE kernel.blob_refs IS 'class=operational; about=which record of the Organization refers to which object';
COMMENT ON COLUMN kernel.blob_refs.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_refs.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_refs.object_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_refs.holder_name IS 'class=operational; note=the kind of record, a name from the code of a part';
COMMENT ON COLUMN kernel.blob_refs.holder_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_refs.created_at IS 'class=operational';

-- An object that may have lost its last reference, put here in the transaction that let go of it and taken by the collecting job a
-- batch at a time, in the order of due_at.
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

COMMENT ON TABLE kernel.blob_candidates IS 'class=operational; about=objects to look at for collection';
COMMENT ON COLUMN kernel.blob_candidates.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_candidates.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_candidates.object_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_candidates.due_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_candidates.created_at IS 'class=operational';

-- A hold on an object: while one is active (released_at is empty) the object is not deleted. A hold is named by the record that
-- placed it (a kind of record and its id, as a reference is), so two cases that hold the same object do not release each other's;
-- the reason is in that record, not here. Two kinds of holder: the customer (placed and lifted by the Organization) and the platform
-- (placed and lifted only through the platform's door; a platform hold on the zero object suspends the whole Organization: it can be
-- read and nothing can be written). Any active hold refuses the deletion of the Organization.
CREATE TABLE kernel.blob_holds (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    object_id uuid NOT NULL,
    holder_name text NOT NULL,
    holder_id uuid NOT NULL,
    holder_kind text NOT NULL DEFAULT 'customer',
    placed_at timestamptz NOT NULL DEFAULT now(),
    released_at timestamptz,
    CONSTRAINT blob_holds_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_holds_holder_name_check CHECK (length(holder_name) BETWEEN 1 AND 64 AND holder_name ~ '^[a-z][a-z0-9_.-]*$'),
    CONSTRAINT blob_holds_holder_kind_check CHECK (holder_kind IN ('customer', 'platform'))
);

-- One active hold of a holder on an object; the holds of an object; the active holds; the active platform holds.
CREATE UNIQUE INDEX blob_holds_org_id_object_id_holder_key ON kernel.blob_holds (org_id, object_id, holder_kind, holder_name, holder_id) WHERE released_at IS NULL;
CREATE INDEX blob_holds_org_id_object_id_idx ON kernel.blob_holds (org_id, object_id, id);
CREATE INDEX blob_holds_org_id_active_idx ON kernel.blob_holds (org_id, id) WHERE released_at IS NULL;
CREATE INDEX blob_holds_org_id_platform_idx ON kernel.blob_holds (org_id, id) WHERE released_at IS NULL AND holder_kind = 'platform';

SELECT kernel.wall('kernel.blob_holds');

COMMENT ON TABLE kernel.blob_holds IS 'class=operational; about=the holds that keep objects, or the whole Organization, from being deleted';
COMMENT ON COLUMN kernel.blob_holds.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_holds.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_holds.object_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_holds.holder_name IS 'class=operational; note=the kind of record that placed the hold, a name from the code of a part';
COMMENT ON COLUMN kernel.blob_holds.holder_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_holds.holder_kind IS 'class=operational';
COMMENT ON COLUMN kernel.blob_holds.placed_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_holds.released_at IS 'class=operational';

-- An upload session: one object being uploaded (the object will have the session's id), from its creation to its commit, holding a
-- reservation of the Organization's quota until it ends. States: open (parts may be uploaded and the session committed until
-- expires_at), committed (the object exists; the row stays until expires_at so a retry of the commit finds it), closing (claimed to
-- be abandoned; the store is being cleaned), closed (cleaned, the reservation returned). Only one of commit and close wins the row:
-- both are an UPDATE that wants the state open. The reservation is kept as parallel arrays: the slices and how much from each.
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
    key_version int4,
    content_digest_sealed bytea,
    content_check text NOT NULL DEFAULT 'none',
    content_scope uuid,
    is_cache bool NOT NULL DEFAULT false,
    source_object_id uuid,
    holder_name text NOT NULL,
    holder_id uuid NOT NULL,
    retention_days int4 NOT NULL,
    lifetime_days int4 NOT NULL DEFAULT 0,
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
    CONSTRAINT blob_sessions_upload_token_check CHECK (upload_token IS NULL OR length(upload_token) BETWEEN 1 AND 1024),
    CONSTRAINT blob_sessions_size_check CHECK (size >= 0 AND plain_size >= 0 AND part_size >= 0 AND part_count BETWEEN 1 AND 10000),
    CONSTRAINT blob_sessions_seal_mode_check CHECK (seal_mode IN ('none', 'hosted', 'client')),
    CONSTRAINT blob_sessions_key_version_check CHECK ((seal_mode = 'hosted') = (key_version IS NOT NULL) AND (key_version IS NULL OR key_version >= 1)),
    CONSTRAINT blob_sessions_content_digest_sealed_check CHECK (octet_length(content_digest_sealed) >= 62 AND get_byte(content_digest_sealed, 0) = 1),
    CONSTRAINT blob_sessions_content_check_check CHECK (content_check IN ('none', 'asserted', 'verified')),
    CONSTRAINT blob_sessions_content_digest_check CHECK ((content_check = 'none') = (content_digest_sealed IS NULL)),
    CONSTRAINT blob_sessions_cache_check CHECK (is_cache OR source_object_id IS NULL),
    CONSTRAINT blob_sessions_holder_name_check CHECK (length(holder_name) BETWEEN 1 AND 64 AND holder_name ~ '^[a-z][a-z0-9_.-]*$'),
    CONSTRAINT blob_sessions_closed_reason_check CHECK (closed_reason IS NULL OR closed_reason IN ('aborted', 'expired')),
    CONSTRAINT blob_sessions_retention_days_check CHECK (retention_days BETWEEN 0 AND 36500),
    CONSTRAINT blob_sessions_lifetime_days_check CHECK (lifetime_days BETWEEN 0 AND 36500)
);

-- The open sessions of a kind at a store (a store cannot leave a policy while uploads to it are open); the sessions whose time is
-- up, oldest first, whatever their state.
CREATE INDEX blob_sessions_org_id_kind_name_store_idx ON kernel.blob_sessions (org_id, kind_name, store) WHERE state IN ('open', 'closing');
CREATE INDEX blob_sessions_org_id_expires_at_idx ON kernel.blob_sessions (org_id, expires_at, id);

SELECT kernel.wall('kernel.blob_sessions');

COMMENT ON TABLE kernel.blob_sessions IS 'class=customer-content; about=uploads in progress and the quota each holds';
COMMENT ON COLUMN kernel.blob_sessions.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.kind_name IS 'class=operational; note=a kind the part declares in code';
COMMENT ON COLUMN kernel.blob_sessions.state IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.store IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.store_key IS 'class=operational; note=made of the Organization, the kind and the generated id only';
COMMENT ON COLUMN kernel.blob_sessions.upload_token IS 'class=operational; note=the id the store gave the multipart upload';
COMMENT ON COLUMN kernel.blob_sessions.is_multipart IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.plain_size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.part_size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.part_count IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.seal_mode IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.key_version IS 'class=operational; note=the version of the Organization data key, never a key';
COMMENT ON COLUMN kernel.blob_sessions.content_digest_sealed IS 'class=customer-content; enc=sealed; purpose=checking that the uploaded bytes are the content declared or computed; retention=row-lifetime; note=the SHA-256 of the plaintext';
COMMENT ON COLUMN kernel.blob_sessions.content_check IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.content_scope IS 'class=operational; note=the id of the repository the content belongs to, never a name';
COMMENT ON COLUMN kernel.blob_sessions.is_cache IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.source_object_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.holder_name IS 'class=operational; note=the kind of record, a name from the code of a part';
COMMENT ON COLUMN kernel.blob_sessions.holder_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.retention_days IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.lifetime_days IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.slices IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.slice_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.slice_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.closed_reason IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_sessions.finished_at IS 'class=operational';

-- A part of an upload: its size, the SHA-256 of its stored bytes (the ciphertext of a sealed part), recorded once, and the ETag the
-- store gave it. Kept until the session row goes.
CREATE TABLE kernel.blob_parts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    session_id uuid NOT NULL,
    part_number int4 NOT NULL,
    size bigint NOT NULL,
    checksum bytea NOT NULL,
    etag text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_parts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_parts_org_id_session_id_part_number_key UNIQUE (org_id, session_id, part_number),
    CONSTRAINT blob_parts_part_number_check CHECK (part_number BETWEEN 1 AND 10000),
    CONSTRAINT blob_parts_size_check CHECK (size >= 0),
    CONSTRAINT blob_parts_checksum_check CHECK (octet_length(checksum) = 32),
    CONSTRAINT blob_parts_etag_check CHECK (length(etag) BETWEEN 1 AND 200)
);

SELECT kernel.wall('kernel.blob_parts');

COMMENT ON TABLE kernel.blob_parts IS 'class=operational; about=the parts of uploads in progress';
COMMENT ON COLUMN kernel.blob_parts.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_parts.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_parts.session_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_parts.part_number IS 'class=operational';
COMMENT ON COLUMN kernel.blob_parts.size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_parts.checksum IS 'class=operational; note=the SHA-256 of the stored bytes of the part, which for a sealed part are ciphertext';
COMMENT ON COLUMN kernel.blob_parts.etag IS 'class=operational';
COMMENT ON COLUMN kernel.blob_parts.created_at IS 'class=operational';

-- The quota of an Organization, as slices: what it may still take is split over a few rows, and a request takes from one it can lock
-- without waiting. The sum of the slices is never more than what is left of the limit; nothing in it is ever negative.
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

COMMENT ON TABLE kernel.blob_quota_slices IS 'class=operational; about=what each Organization may still store, split into slices';
COMMENT ON COLUMN kernel.blob_quota_slices.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_slices.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_slices.slice IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_slices.free_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_slices.free_objects IS 'class=operational';

-- What the Organization has used (in committed objects, tombstoned ones included until their bytes are gone) and what uploads in
-- progress hold. Only the fold writes the counts, from the changes below. The row is also the one every sync of the limits writes
-- first, so two syncs never credit the same change twice.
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

COMMENT ON TABLE kernel.blob_quota_totals IS 'class=operational; about=what each Organization uses and holds, and when the erasure of its bytes began';
COMMENT ON COLUMN kernel.blob_quota_totals.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.used_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.used_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.held_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.held_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.erasing_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.erase_due_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_totals.limits_synced_at IS 'class=operational';

-- A change of the quota, written by the request that made it and folded into the totals and the slices by a job, a batch at a time.
-- A request never updates a total or credits a slice itself, so nothing waits for anything.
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

CREATE INDEX blob_quota_changes_org_id_created_at_idx ON kernel.blob_quota_changes (org_id, created_at, id);

SELECT kernel.wall('kernel.blob_quota_changes');

COMMENT ON TABLE kernel.blob_quota_changes IS 'class=operational; about=changes of the quota not yet folded into the totals';
COMMENT ON COLUMN kernel.blob_quota_changes.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.slice IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.d_free_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.d_free_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.d_used_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.d_used_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.d_held_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.d_held_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_quota_changes.created_at IS 'class=operational';
