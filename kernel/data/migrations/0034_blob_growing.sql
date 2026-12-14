-- Growing objects: an object of the blob part written in parts by one writer over a long time (the log of a pipeline step),
-- readable from its start while it is written, then committed once with its final size and made an ordinary object. Each part
-- (a segment) is its own object at the store, under a key made of the Organization, the kind and the segment's generated id;
-- these tables say which segments make which growing object, in order, and who may write it now.
--
-- Nothing an append does updates a row that other requests of the Organization also update: an append inserts its segment and
-- advances the row of its own object, in one statement. Room in the quota is reserved in steps, from the same slices the
-- uploads take from, so an append touches a slice only when its object has used the step it holds.

-- A growing object. Its id is the id of the object it becomes. States: growing (appends are taken from the holder of the lease),
-- committed (its final size and digest are fixed; it is being made an ordinary object), composed (the ordinary object exists; the
-- segments wait out a grace period before they are removed), abandoned (claimed for removal: nobody wrote for too long, or the
-- writer gave up), quarantined (committed, but it cannot be made an object: a part's bytes are not what was written, or its kind
-- is now sealed by the uploader; it is kept, as a quarantined object is, until an operator acts). plain_size is how many bytes of content are durable; size is what the segments hold at the store. The lease is
-- a token that grows by one at each takeover, so a writer whose lease was taken can never append again. The reservation of the
-- quota is kept as on a session, as parallel arrays; reserved_bytes is their sum. The SHA-256 of the whole plaintext a writer
-- declares at the commit is sealed under the Organization's key, as on a session.
CREATE TABLE kernel.blob_growing (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    state text NOT NULL DEFAULT 'growing',
    store text NOT NULL,
    seal_mode text NOT NULL,
    key_version int4,
    placement_generation int8 NOT NULL,
    holder_name text NOT NULL,
    holder_id uuid NOT NULL,
    lease_token int8 NOT NULL,
    lease_expires_at timestamptz NOT NULL,
    plain_size bigint NOT NULL DEFAULT 0,
    size bigint NOT NULL DEFAULT 0,
    segments int4 NOT NULL DEFAULT 0,
    reserved_bytes bigint NOT NULL,
    slices int2[] NOT NULL,
    slice_bytes bigint[] NOT NULL,
    slice_objects bigint[] NOT NULL,
    content_digest_sealed bytea,
    content_check text NOT NULL DEFAULT 'none',
    created_at timestamptz NOT NULL DEFAULT now(),
    written_at timestamptz NOT NULL,
    committed_at timestamptz,
    composed_at timestamptz,
    quarantined_at timestamptz,
    CONSTRAINT blob_growing_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_growing_kind_name_check CHECK (length(kind_name) BETWEEN 1 AND 32),
    CONSTRAINT blob_growing_state_check CHECK (state IN ('growing', 'committed', 'composed', 'abandoned', 'quarantined')),
    CONSTRAINT blob_growing_store_check CHECK (length(store) BETWEEN 1 AND 64),
    CONSTRAINT blob_growing_seal_mode_check CHECK (seal_mode IN ('none', 'hosted')),
    CONSTRAINT blob_growing_key_version_check CHECK ((seal_mode = 'hosted') = (key_version IS NOT NULL) AND (key_version IS NULL OR key_version >= 1)),
    CONSTRAINT blob_growing_placement_generation_check CHECK (placement_generation >= 1),
    CONSTRAINT blob_growing_holder_name_check CHECK (length(holder_name) BETWEEN 1 AND 64 AND holder_name ~ '^[a-z][a-z0-9_.-]*$'),
    CONSTRAINT blob_growing_lease_token_check CHECK (lease_token >= 1),
    CONSTRAINT blob_growing_size_check CHECK (plain_size >= 0 AND size >= 0 AND segments >= 0 AND size <= reserved_bytes),
    CONSTRAINT blob_growing_content_digest_sealed_check CHECK (octet_length(content_digest_sealed) >= 62 AND get_byte(content_digest_sealed, 0) = 1),
    CONSTRAINT blob_growing_content_check_check CHECK (content_check IN ('none', 'asserted')),
    CONSTRAINT blob_growing_content_digest_check CHECK ((content_check = 'none') = (content_digest_sealed IS NULL)),
    CONSTRAINT blob_growing_committed_check CHECK ((state IN ('growing', 'abandoned')) = (committed_at IS NULL)),
    CONSTRAINT blob_growing_composed_check CHECK ((state = 'composed') = (composed_at IS NOT NULL)),
    CONSTRAINT blob_growing_quarantined_check CHECK ((state = 'quarantined') = (quarantined_at IS NOT NULL))
);

-- The growing objects nobody has written for longest, for the sweep of abandoned ones; the committed ones, oldest first, for the
-- sweep that makes them ordinary objects when their job was lost; the composed and the abandoned ones, for the removal of their
-- segments; the quarantined ones, which each sweep names until an operator acts.
CREATE INDEX blob_growing_org_id_written_at_idx ON kernel.blob_growing (org_id, written_at, id) WHERE state = 'growing';
CREATE INDEX blob_growing_org_id_committed_at_idx ON kernel.blob_growing (org_id, committed_at, id) WHERE state = 'committed';
CREATE INDEX blob_growing_org_id_ended_idx ON kernel.blob_growing (org_id, composed_at, id) WHERE state IN ('composed', 'abandoned');
CREATE INDEX blob_growing_org_id_quarantined_at_idx ON kernel.blob_growing (org_id, quarantined_at, id) WHERE state = 'quarantined';

SELECT kernel.wall('kernel.blob_growing');

COMMENT ON TABLE kernel.blob_growing IS 'class=customer-content; about=objects being written in parts and readable while they grow';
COMMENT ON COLUMN kernel.blob_growing.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.kind_name IS 'class=operational; note=a kind the part declares in code';
COMMENT ON COLUMN kernel.blob_growing.state IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.store IS 'class=operational; note=the id of a store the operator registered';
COMMENT ON COLUMN kernel.blob_growing.seal_mode IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.key_version IS 'class=operational; note=the version of the Organization data key, never a key';
COMMENT ON COLUMN kernel.blob_growing.placement_generation IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.holder_name IS 'class=operational; note=the kind of record, a name from the code of a part';
COMMENT ON COLUMN kernel.blob_growing.holder_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.lease_token IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.lease_expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.plain_size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.segments IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.reserved_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.slices IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.slice_bytes IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.slice_objects IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.content_digest_sealed IS 'class=customer-content; enc=sealed; purpose=checking that the object made from the parts is the content the writer declared; retention=row-lifetime; note=the SHA-256 of the plaintext';
COMMENT ON COLUMN kernel.blob_growing.content_check IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.written_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.committed_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.composed_at IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing.quarantined_at IS 'class=operational';

-- A segment of a growing object: where its content starts and how long it is, the size and SHA-256 of its stored bytes (the
-- ciphertext of a sealed segment), and the SHA-256 of its plaintext, sealed for its row, which tells a repeated append from another
-- one at the same place. Its id is the id in its key at the store. A segment is never changed; it goes with its object.
CREATE TABLE kernel.blob_growing_parts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    object_id uuid NOT NULL,
    plain_offset bigint NOT NULL,
    plain_size bigint NOT NULL,
    size bigint NOT NULL,
    checksum bytea NOT NULL,
    content_digest_sealed bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT blob_growing_parts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT blob_growing_parts_org_id_object_id_plain_offset_key UNIQUE (org_id, object_id, plain_offset),
    CONSTRAINT blob_growing_parts_size_check CHECK (plain_offset >= 0 AND plain_size > 0 AND size >= plain_size),
    CONSTRAINT blob_growing_parts_checksum_check CHECK (octet_length(checksum) = 32),
    CONSTRAINT blob_growing_parts_content_digest_sealed_check CHECK (octet_length(content_digest_sealed) >= 62 AND get_byte(content_digest_sealed, 0) = 1)
);

SELECT kernel.wall('kernel.blob_growing_parts');

COMMENT ON TABLE kernel.blob_growing_parts IS 'class=customer-content; about=the parts of growing objects, in order';
COMMENT ON COLUMN kernel.blob_growing_parts.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing_parts.id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing_parts.object_id IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing_parts.plain_offset IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing_parts.plain_size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing_parts.size IS 'class=operational';
COMMENT ON COLUMN kernel.blob_growing_parts.checksum IS 'class=operational; note=the SHA-256 of the stored bytes of the part, which for a sealed part are ciphertext';
COMMENT ON COLUMN kernel.blob_growing_parts.content_digest_sealed IS 'class=customer-content; enc=sealed; purpose=telling a repeated append from different content at the same place; retention=row-lifetime; note=the SHA-256 of the plaintext of the part';
COMMENT ON COLUMN kernel.blob_growing_parts.created_at IS 'class=operational';
