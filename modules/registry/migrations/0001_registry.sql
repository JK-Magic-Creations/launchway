-- The container registry of an Organization. A repository is found by its name, the whole path after the Organization in its
-- address; the Project it lives in is a property of its record and no part of the address. What a repository holds is its own:
-- every lookup by digest names the repository, and a digest is kept sealed, with a blind index to find it by.
--
-- contents holds every object of blob storage the module owns: its id is what holds the object there. A content with no size is an
-- upload under way. A content no link and no manifest refers to is let go by the collection, once blob storage has made its object.
CREATE TABLE registry.repositories (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_by_kind text NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT repositories_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT repositories_org_id_name_key UNIQUE (org_id, name),
    CONSTRAINT repositories_name_check CHECK (
        length(name) BETWEEN 1 AND 255
        AND name ~ '^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*$'),
    CONSTRAINT repositories_created_by_kind_check CHECK (created_by_kind IN ('person', 'service', 'agent', 'operator'))
);

SELECT kernel.wall('registry.repositories');

CREATE TABLE registry.contents (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    kind text NOT NULL,
    object_id uuid,
    lease_token bigint NOT NULL DEFAULT 0,
    size bigint,
    started_by_kind text NOT NULL,
    started_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    touched_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT contents_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT contents_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES registry.repositories (org_id, id),
    CONSTRAINT contents_kind_check CHECK (kind IN ('blob', 'manifest')),
    CONSTRAINT contents_size_check CHECK (size >= 0),
    CONSTRAINT contents_started_by_kind_check CHECK (started_by_kind IN ('person', 'service', 'agent', 'operator'))
);

CREATE INDEX contents_org_id_repository_id_idx ON registry.contents (org_id, repository_id, id);
CREATE INDEX contents_org_id_touched_at_idx ON registry.contents (org_id, touched_at, id);

SELECT kernel.wall('registry.contents');

CREATE TABLE registry.links (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    content_id uuid NOT NULL,
    digest_sealed bytea NOT NULL,
    digest_bidx bytea NOT NULL,
    touched_at timestamptz NOT NULL DEFAULT now(),
    collected_at timestamptz,
    CONSTRAINT links_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT links_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES registry.repositories (org_id, id),
    CONSTRAINT links_content_fkey FOREIGN KEY (org_id, content_id) REFERENCES registry.contents (org_id, id),
    CONSTRAINT links_digest_sealed_check CHECK (octet_length(digest_sealed) >= 62 AND get_byte(digest_sealed, 0) = 1)
);

CREATE UNIQUE INDEX links_org_id_repository_id_digest_bidx_key ON registry.links (org_id, repository_id, digest_bidx);
CREATE INDEX links_org_id_content_id_idx ON registry.links (org_id, content_id);
CREATE INDEX links_org_id_touched_at_idx ON registry.links (org_id, touched_at, id) WHERE collected_at IS NULL;
CREATE INDEX links_org_id_collected_at_idx ON registry.links (org_id, collected_at, id) WHERE collected_at IS NOT NULL;

SELECT kernel.wall('registry.links');

CREATE TABLE registry.manifests (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    content_id uuid NOT NULL,
    digest_sealed bytea NOT NULL,
    digest_bidx bytea NOT NULL,
    media_type text NOT NULL,
    size bigint NOT NULL,
    total_size bigint NOT NULL,
    pushed_by_kind text NOT NULL,
    pushed_by uuid NOT NULL,
    pushed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT manifests_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT manifests_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES registry.repositories (org_id, id),
    CONSTRAINT manifests_content_fkey FOREIGN KEY (org_id, content_id) REFERENCES registry.contents (org_id, id),
    CONSTRAINT manifests_digest_sealed_check CHECK (octet_length(digest_sealed) >= 62 AND get_byte(digest_sealed, 0) = 1),
    CONSTRAINT manifests_media_type_check CHECK (media_type IN (
        'application/vnd.oci.image.manifest.v1+json', 'application/vnd.oci.image.index.v1+json',
        'application/vnd.docker.distribution.manifest.v2+json', 'application/vnd.docker.distribution.manifest.list.v2+json')),
    CONSTRAINT manifests_size_check CHECK (size > 0 AND total_size >= 0),
    CONSTRAINT manifests_pushed_by_kind_check CHECK (pushed_by_kind IN ('person', 'service', 'agent', 'operator'))
);

CREATE UNIQUE INDEX manifests_org_id_repository_id_digest_bidx_key ON registry.manifests (org_id, repository_id, digest_bidx);
CREATE INDEX manifests_org_id_content_id_idx ON registry.manifests (org_id, content_id);

SELECT kernel.wall('registry.manifests');

-- What a manifest names: the blobs (through the links of its repository) and, for an index, the manifests. The keys hold them: a
-- link or a manifest that something names cannot be removed.
CREATE TABLE registry.manifest_needs (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    manifest_id uuid NOT NULL,
    link_id uuid,
    child_id uuid,
    CONSTRAINT manifest_needs_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT manifest_needs_manifest_fkey FOREIGN KEY (org_id, manifest_id) REFERENCES registry.manifests (org_id, id) ON DELETE CASCADE,
    CONSTRAINT manifest_needs_link_fkey FOREIGN KEY (org_id, link_id) REFERENCES registry.links (org_id, id),
    CONSTRAINT manifest_needs_child_fkey FOREIGN KEY (org_id, child_id) REFERENCES registry.manifests (org_id, id),
    CONSTRAINT manifest_needs_one_check CHECK ((link_id IS NULL) <> (child_id IS NULL))
);

CREATE INDEX manifest_needs_org_id_manifest_id_idx ON registry.manifest_needs (org_id, manifest_id);
CREATE INDEX manifest_needs_org_id_link_id_idx ON registry.manifest_needs (org_id, link_id) WHERE link_id IS NOT NULL;
CREATE INDEX manifest_needs_org_id_child_id_idx ON registry.manifest_needs (org_id, child_id) WHERE child_id IS NOT NULL;

SELECT kernel.wall('registry.manifest_needs');

CREATE TABLE registry.tags (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    name text NOT NULL,
    name_key bytea NOT NULL,
    manifest_id uuid NOT NULL,
    moved_by_kind text NOT NULL,
    moved_by uuid NOT NULL,
    moved_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tags_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT tags_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES registry.repositories (org_id, id),
    CONSTRAINT tags_manifest_fkey FOREIGN KEY (org_id, manifest_id) REFERENCES registry.manifests (org_id, id),
    CONSTRAINT tags_name_check CHECK (name ~ '^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$'),
    CONSTRAINT tags_name_key_check CHECK (octet_length(name_key) BETWEEN 1 AND 128),
    CONSTRAINT tags_moved_by_kind_check CHECK (moved_by_kind IN ('person', 'service', 'agent', 'operator'))
);

-- One tag of a name in a repository, in any case apart; the list of tags reads this index in the order of the names' bytes.
CREATE UNIQUE INDEX tags_org_id_repository_id_name_key_key ON registry.tags (org_id, repository_id, name_key);
CREATE INDEX tags_org_id_manifest_id_idx ON registry.tags (org_id, manifest_id);

SELECT kernel.wall('registry.tags');

CREATE TABLE registry.pull_counts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    counted_on date NOT NULL,
    pulls bigint NOT NULL,
    CONSTRAINT pull_counts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_counts_org_id_repository_id_counted_on_key UNIQUE (org_id, repository_id, counted_on),
    CONSTRAINT pull_counts_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES registry.repositories (org_id, id),
    CONSTRAINT pull_counts_pulls_check CHECK (pulls > 0)
);

SELECT kernel.wall('registry.pull_counts');

COMMENT ON TABLE registry.repositories IS 'class=operational; about=the image repositories of an Organization';
COMMENT ON COLUMN registry.repositories.org_id IS 'class=operational';
COMMENT ON COLUMN registry.repositories.id IS 'class=operational';
COMMENT ON COLUMN registry.repositories.name IS 'class=operational; note=an address: the path after the Organization, as a client writes it';
COMMENT ON COLUMN registry.repositories.created_by_kind IS 'class=operational';
COMMENT ON COLUMN registry.repositories.created_by IS 'class=operational';
COMMENT ON COLUMN registry.repositories.created_at IS 'class=operational';

COMMENT ON TABLE registry.contents IS 'class=operational; about=the objects of blob storage the registry holds, and the uploads under way';
COMMENT ON COLUMN registry.contents.org_id IS 'class=operational';
COMMENT ON COLUMN registry.contents.id IS 'class=operational; note=what holds the object in blob storage';
COMMENT ON COLUMN registry.contents.repository_id IS 'class=operational; note=the repository the bytes were sent to';
COMMENT ON COLUMN registry.contents.kind IS 'class=operational';
COMMENT ON COLUMN registry.contents.object_id IS 'class=operational';
COMMENT ON COLUMN registry.contents.lease_token IS 'class=operational; note=the number of the writer of the upload, a fencing counter';
COMMENT ON COLUMN registry.contents.size IS 'class=operational; note=empty while the upload is under way';
COMMENT ON COLUMN registry.contents.started_by_kind IS 'class=operational';
COMMENT ON COLUMN registry.contents.started_by IS 'class=operational';
COMMENT ON COLUMN registry.contents.created_at IS 'class=operational';
COMMENT ON COLUMN registry.contents.touched_at IS 'class=operational';

COMMENT ON TABLE registry.links IS 'class=customer-content; about=the blobs of each repository, by digest';
COMMENT ON COLUMN registry.links.org_id IS 'class=operational';
COMMENT ON COLUMN registry.links.id IS 'class=operational';
COMMENT ON COLUMN registry.links.repository_id IS 'class=operational';
COMMENT ON COLUMN registry.links.content_id IS 'class=operational';
COMMENT ON COLUMN registry.links.digest_sealed IS 'class=customer-content; enc=sealed; note=the digest of the blob, which tells what the Organization stores';
COMMENT ON COLUMN registry.links.digest_bidx IS 'class=customer-content; enc=blind; blind_of=digest_sealed';
COMMENT ON COLUMN registry.links.touched_at IS 'class=operational';
COMMENT ON COLUMN registry.links.collected_at IS 'class=operational; note=when the collection stopped showing it, removed after the grace unless a manifest takes it back';

COMMENT ON TABLE registry.manifests IS 'class=customer-content; about=the manifests of each repository';
COMMENT ON COLUMN registry.manifests.org_id IS 'class=operational';
COMMENT ON COLUMN registry.manifests.id IS 'class=operational';
COMMENT ON COLUMN registry.manifests.repository_id IS 'class=operational';
COMMENT ON COLUMN registry.manifests.content_id IS 'class=operational';
COMMENT ON COLUMN registry.manifests.digest_sealed IS 'class=customer-content; enc=sealed; note=the digest of the manifest';
COMMENT ON COLUMN registry.manifests.digest_bidx IS 'class=customer-content; enc=blind; blind_of=digest_sealed';
COMMENT ON COLUMN registry.manifests.media_type IS 'class=operational; note=one of the media types of a manifest the registry takes';
COMMENT ON COLUMN registry.manifests.size IS 'class=operational';
COMMENT ON COLUMN registry.manifests.total_size IS 'class=operational; note=the sizes of what it names, added up';
COMMENT ON COLUMN registry.manifests.pushed_by_kind IS 'class=operational';
COMMENT ON COLUMN registry.manifests.pushed_by IS 'class=operational';
COMMENT ON COLUMN registry.manifests.pushed_at IS 'class=operational';

COMMENT ON TABLE registry.manifest_needs IS 'class=operational; about=what each manifest names';
COMMENT ON COLUMN registry.manifest_needs.org_id IS 'class=operational';
COMMENT ON COLUMN registry.manifest_needs.id IS 'class=operational';
COMMENT ON COLUMN registry.manifest_needs.manifest_id IS 'class=operational';
COMMENT ON COLUMN registry.manifest_needs.link_id IS 'class=operational';
COMMENT ON COLUMN registry.manifest_needs.child_id IS 'class=operational';

COMMENT ON TABLE registry.tags IS 'class=operational; about=the tags of each repository';
COMMENT ON COLUMN registry.tags.org_id IS 'class=operational';
COMMENT ON COLUMN registry.tags.id IS 'class=operational';
COMMENT ON COLUMN registry.tags.repository_id IS 'class=operational';
COMMENT ON COLUMN registry.tags.name IS 'class=operational; note=a name a person gives, as a ref name is';
COMMENT ON COLUMN registry.tags.name_key IS 'class=operational; note=the name as bytes';
COMMENT ON COLUMN registry.tags.manifest_id IS 'class=operational';
COMMENT ON COLUMN registry.tags.moved_by_kind IS 'class=operational';
COMMENT ON COLUMN registry.tags.moved_by IS 'class=operational';
COMMENT ON COLUMN registry.tags.moved_at IS 'class=operational';

COMMENT ON TABLE registry.pull_counts IS 'class=operational; about=how many times the manifests of a repository were pulled each day';
COMMENT ON COLUMN registry.pull_counts.org_id IS 'class=operational';
COMMENT ON COLUMN registry.pull_counts.id IS 'class=operational';
COMMENT ON COLUMN registry.pull_counts.repository_id IS 'class=operational';
COMMENT ON COLUMN registry.pull_counts.counted_on IS 'class=operational';
COMMENT ON COLUMN registry.pull_counts.pulls IS 'class=operational';
