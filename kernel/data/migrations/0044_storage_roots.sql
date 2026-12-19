-- The disk a part keeps its data on, and who it is for. A Git server's repositories, or a blob placement's objects, live in a
-- directory (a root) that the database does not hold, so the database cannot tell a root that was swapped for another, restored
-- from an old copy or mounted empty by mistake from the one it recorded. This row is the database's half of the proof: the id of the
-- root of one holder of one kind, which is also written into a marker in the root itself. A server that starts compares the two
-- and refuses a root that is not the one recorded.
--
-- The holder is whoever keeps the disk: the name a Git server of this installation runs under, not an Organization (the root is
-- shared by every Organization that server holds). One root belongs to one holder, and one holder has one root: a second server
-- of the same holder with a root of its own is refused. in_use says that data has been put on the root, so an empty root is then
-- a fault and not a first start. The table holds a handful of rows for the life of the installation (one for each holder), never
-- one for each Organization.
CREATE TABLE kernel.storage_roots (
    id uuid NOT NULL,
    kind text NOT NULL,
    holder text NOT NULL,
    in_use boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    adopted_at timestamptz,
    CONSTRAINT storage_roots_pkey PRIMARY KEY (id),
    CONSTRAINT storage_roots_kind_holder_key UNIQUE (kind, holder),
    CONSTRAINT storage_roots_kind_check CHECK (kind ~ '^[a-z][a-z0-9_]{0,31}(:[a-z0-9_.-]{1,64})?$'),
    CONSTRAINT storage_roots_holder_check CHECK (length(holder) BETWEEN 1 AND 100)
);

COMMENT ON TABLE kernel.storage_roots IS 'class=operational; about=the id of the root directory one holder of one kind keeps its data on, the database half of the marker in the root';
COMMENT ON COLUMN kernel.storage_roots.id IS 'class=operational; note=the id written into the marker of the root';
COMMENT ON COLUMN kernel.storage_roots.kind IS 'class=operational; note=what the root holds: git, or blob:<placement>';
COMMENT ON COLUMN kernel.storage_roots.holder IS 'class=operational; note=the server or placement that keeps the disk';
COMMENT ON COLUMN kernel.storage_roots.in_use IS 'class=operational; note=data was put on the root, so it is never empty again unless an operator says so';
COMMENT ON COLUMN kernel.storage_roots.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.storage_roots.adopted_at IS 'class=operational; note=when an operator last made the database and the root agree';
