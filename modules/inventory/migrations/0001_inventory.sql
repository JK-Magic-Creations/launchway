-- The inventory of an Organization: Products, the facts it keeps of the kernel's Projects, their tags and the stars of its members.
-- A Project is the kernel's: a row here adds facts to it and is made by the first write of a person or a rule, so a Project nobody
-- described has no row and is still listed. A fact that a person wrote is marked manual, and what the platform filled in on its
-- own is marked default, so a later automatic fill never overwrites a person's value.
CREATE TABLE inventory.products (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    description text NOT NULL DEFAULT '',
    owner_id uuid,
    importance text,
    source text NOT NULL DEFAULT 'manual',
    is_archived boolean NOT NULL DEFAULT false,
    has_words_pending boolean NOT NULL DEFAULT false,
    words_gen bigint NOT NULL DEFAULT 0,
    words_touched_at timestamptz NOT NULL DEFAULT now(),
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT products_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT products_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT products_slug_check CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,58}[a-z0-9])?$'),
    CONSTRAINT products_description_check CHECK (length(description) <= 1000),
    CONSTRAINT products_importance_check CHECK (importance IS NULL OR importance IN ('critical', 'high', 'medium', 'low')),
    CONSTRAINT products_source_check CHECK (source IN ('manual', 'default', 'external')),
    CONSTRAINT products_version_check CHECK (version > 0)
);

CREATE UNIQUE INDEX products_org_id_slug_key ON inventory.products (org_id, slug);

-- The Products whose words a job is still rewriting, the longest without progress first: what the sweep of stuck jobs reads.
CREATE INDEX products_org_id_words_pending_idx ON inventory.products (org_id, words_touched_at, id) WHERE has_words_pending;

SELECT kernel.wall('inventory.products');

CREATE TABLE inventory.project_facts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    description text NOT NULL DEFAULT '',
    owner_id uuid,
    support_group text,
    importance text,
    product_id uuid,
    links jsonb NOT NULL DEFAULT '[]',
    path bytea NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT 'manual',
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT project_facts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT project_facts_product_id_fkey FOREIGN KEY (org_id, product_id) REFERENCES inventory.products (org_id, id) ON DELETE SET NULL (product_id),
    CONSTRAINT project_facts_description_check CHECK (length(description) <= 1000),
    CONSTRAINT project_facts_support_group_check CHECK (support_group IS NULL OR length(support_group) BETWEEN 1 AND 100),
    CONSTRAINT project_facts_importance_check CHECK (importance IS NULL OR importance IN ('critical', 'high', 'medium', 'low')),
    CONSTRAINT project_facts_links_check CHECK (jsonb_typeof(links) = 'array' AND jsonb_array_length(links) <= 100),
    CONSTRAINT project_facts_path_check CHECK (length(path) <= 4096),
    CONSTRAINT project_facts_source_check CHECK (source IN ('manual', 'default', 'external')),
    CONSTRAINT project_facts_version_check CHECK (version > 0)
);

-- The path of the Project is kept beside its facts, so every list that selects Projects by their facts pages in the order of the
-- paths through an index, whatever the Organization holds. It is written with every write of the facts and is as old as the last one.
-- The Projects of a Product, and the Projects a member owns, each in the order of their paths: the lists with such a filter read these.
CREATE INDEX project_facts_org_id_product_id_path_id_idx ON inventory.project_facts (org_id, product_id, path, id) WHERE product_id IS NOT NULL;
CREATE INDEX project_facts_org_id_owner_id_path_id_idx ON inventory.project_facts (org_id, owner_id, path, id) WHERE owner_id IS NOT NULL;
CREATE INDEX project_facts_org_id_path_id_idx ON inventory.project_facts (org_id, path, id);

SELECT kernel.wall('inventory.project_facts');

CREATE TABLE inventory.project_tags (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    tag text NOT NULL,
    project_id uuid NOT NULL,
    path bytea NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT project_tags_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT project_tags_tag_check CHECK (tag ~ '^[a-z0-9][a-z0-9._-]{0,39}$')
);

-- A Project has a tag once, and the Projects with a tag are one range of this index, in the order of their ids.
CREATE UNIQUE INDEX project_tags_org_id_tag_project_id_key ON inventory.project_tags (org_id, tag, project_id);
-- The Projects with a tag in the order of their paths, for the list with a tag filter.
CREATE INDEX project_tags_org_id_tag_path_project_id_idx ON inventory.project_tags (org_id, tag, path, project_id);
-- The tags of one Project, for the answer that shows them.
CREATE INDEX project_tags_org_id_project_id_idx ON inventory.project_tags (org_id, project_id, tag);

SELECT kernel.wall('inventory.project_tags');

CREATE TABLE inventory.stars (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    member_id uuid NOT NULL,
    project_id uuid NOT NULL,
    path bytea NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stars_pkey PRIMARY KEY (org_id, id)
);

-- A member stars a Project once, and the Projects a member starred are one range of this index.
CREATE UNIQUE INDEX stars_org_id_member_id_project_id_key ON inventory.stars (org_id, member_id, project_id);
-- The Projects a member starred in the order of their paths, for the list of starred Projects.
CREATE INDEX stars_org_id_member_id_path_project_id_idx ON inventory.stars (org_id, member_id, path, project_id);
-- The stars on one Project, for the refresh of its path.
CREATE INDEX stars_org_id_project_id_idx ON inventory.stars (org_id, project_id);

SELECT kernel.wall('inventory.stars');

-- The words by which a Project is found: those of its path, its description, its support group and its tags, in lower case. A search
-- names a word, and the Projects that have it are one range of an index in the order of their paths.
CREATE TABLE inventory.search_terms (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    term text NOT NULL,
    project_id uuid NOT NULL,
    path bytea NOT NULL DEFAULT '',
    CONSTRAINT search_terms_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT search_terms_term_check CHECK (length(term) BETWEEN 1 AND 40),
    CONSTRAINT search_terms_path_check CHECK (length(path) <= 4096)
);

CREATE UNIQUE INDEX search_terms_org_id_term_project_id_key ON inventory.search_terms (org_id, term, project_id);
CREATE INDEX search_terms_org_id_term_path_project_id_idx ON inventory.search_terms (org_id, term, path, project_id);
CREATE INDEX search_terms_org_id_project_id_idx ON inventory.search_terms (org_id, project_id);

SELECT kernel.wall('inventory.search_terms');

COMMENT ON TABLE inventory.products IS 'class=operational; about=the Products of an Organization: the upper record of the inventory that Projects are grouped under';
COMMENT ON COLUMN inventory.products.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.products.id IS 'class=operational';
COMMENT ON COLUMN inventory.products.name IS 'class=operational; note=a label for people to read, no secret';
COMMENT ON COLUMN inventory.products.slug IS 'class=operational; note=the short name the Product is found by, lower case, unique in the Organization';
COMMENT ON COLUMN inventory.products.description IS 'class=operational; note=what the Product is for, free text, no secret';
COMMENT ON COLUMN inventory.products.owner_id IS 'class=operational; note=the id of the member accountable for the Product for the business, never a name';
COMMENT ON COLUMN inventory.products.importance IS 'class=operational; note=critical, high, medium or low, when set';
COMMENT ON COLUMN inventory.products.source IS 'class=operational; note=manual when a person wrote it, default when the platform filled it, external when a connected system gave it';
COMMENT ON COLUMN inventory.products.is_archived IS 'class=operational';
COMMENT ON COLUMN inventory.products.has_words_pending IS 'class=operational; note=true while a background job still rewrites the words of the Product name in its Projects after a rename';
COMMENT ON COLUMN inventory.products.words_touched_at IS 'class=operational; note=when the rename began or the last batch of its words job ran, so a job that stopped making progress is found and queued again';
COMMENT ON COLUMN inventory.products.words_gen IS 'class=operational; note=counts the renames, so a job of an older rename stops when a newer one began';
COMMENT ON COLUMN inventory.products.version IS 'class=operational';
COMMENT ON COLUMN inventory.products.created_at IS 'class=operational';
COMMENT ON COLUMN inventory.products.updated_at IS 'class=operational';
COMMENT ON TABLE inventory.project_facts IS 'class=operational; about=what the inventory says of a Project of the kernel: description, owner, support group, importance, Product and links';
COMMENT ON COLUMN inventory.project_facts.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.project_facts.id IS 'class=operational; note=the id of the kernel Project, which this row adds facts to';
COMMENT ON COLUMN inventory.project_facts.description IS 'class=operational; note=what the Project is for, free text, no secret';
COMMENT ON COLUMN inventory.project_facts.owner_id IS 'class=operational; note=the id of the member accountable for the Project, never a name';
COMMENT ON COLUMN inventory.project_facts.support_group IS 'class=operational; note=a label of the group that supports it, no name of a person';
COMMENT ON COLUMN inventory.project_facts.importance IS 'class=operational; note=critical, high, medium or low, when set';
COMMENT ON COLUMN inventory.project_facts.product_id IS 'class=operational; note=the Product the Project is part of, when it is part of one';
COMMENT ON COLUMN inventory.project_facts.links IS 'class=operational; note=a JSON array of label and url pairs with http or https addresses, no credential';
COMMENT ON COLUMN inventory.project_facts.path IS 'class=operational; note=the path of the Project as it was at the last write of its facts';
COMMENT ON COLUMN inventory.project_facts.source IS 'class=operational; note=manual when a person wrote any of it, default when the platform filled it, external when a connected system gave it';
COMMENT ON COLUMN inventory.project_facts.version IS 'class=operational';
COMMENT ON COLUMN inventory.project_facts.created_at IS 'class=operational';
COMMENT ON COLUMN inventory.project_facts.updated_at IS 'class=operational';
COMMENT ON TABLE inventory.project_tags IS 'class=operational; about=the tags of a Project, one row each';
COMMENT ON COLUMN inventory.project_tags.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.project_tags.id IS 'class=operational';
COMMENT ON COLUMN inventory.project_tags.tag IS 'class=operational; note=a lower-case label';
COMMENT ON COLUMN inventory.project_tags.project_id IS 'class=operational; note=the id of the kernel Project';
COMMENT ON COLUMN inventory.project_tags.path IS 'class=operational; note=the path of the Project as it was at the last write of its facts';
COMMENT ON COLUMN inventory.project_tags.created_at IS 'class=operational';
COMMENT ON TABLE inventory.stars IS 'class=operational; about=the Projects a member marked to find again: the own bookmark of a person';
COMMENT ON COLUMN inventory.stars.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.stars.id IS 'class=operational';
COMMENT ON COLUMN inventory.stars.member_id IS 'class=operational; note=the id of the member who starred, never a name';
COMMENT ON COLUMN inventory.stars.project_id IS 'class=operational; note=the id of the kernel Project';
COMMENT ON COLUMN inventory.stars.path IS 'class=operational; note=the path of the Project as it was at the last write of its facts';
COMMENT ON COLUMN inventory.stars.created_at IS 'class=operational';
COMMENT ON TABLE inventory.search_terms IS 'class=operational; about=the words by which a Project is found, one row each';
COMMENT ON COLUMN inventory.search_terms.org_id IS 'class=operational';
COMMENT ON COLUMN inventory.search_terms.id IS 'class=operational';
COMMENT ON COLUMN inventory.search_terms.term IS 'class=operational; note=a lower-case word of the path, description, support group or tags, no secret';
COMMENT ON COLUMN inventory.search_terms.project_id IS 'class=operational; note=the id of the kernel Project';
COMMENT ON COLUMN inventory.search_terms.path IS 'class=operational; note=the path of the Project as it was at the last write of its facts';
