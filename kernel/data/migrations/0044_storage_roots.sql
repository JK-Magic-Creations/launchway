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
COMMENT ON COLUMN kernel.storage_roots.kind IS 'class=operational; note=what the root holds, git or a blob placement';
COMMENT ON COLUMN kernel.storage_roots.holder IS 'class=operational; note=the server or placement that keeps the disk';
COMMENT ON COLUMN kernel.storage_roots.in_use IS 'class=operational; note=data was put on the root, so it is never empty again unless an operator says so';
COMMENT ON COLUMN kernel.storage_roots.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.storage_roots.adopted_at IS 'class=operational; note=when an operator last made the database and the root agree';

-- The id of a root, and its being in use, are changed only from the login that owns the table, which is the login of the operator's
-- adopt command. The application login makes the row at the first start of a holder (an INSERT) and marks the root in use (false to
-- true, which is all it ever does); it cannot change the id, take the in-use mark back, change who the row is for, change the time
-- of an adopt or remove the row. Whoever could run the server's code, in a pod or through one flaw, then cannot tell the server
-- that another disk is the right one. The table is new, so the trigger is made with it: no build already running writes to it.
CREATE FUNCTION kernel.storage_roots_owner_only() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $storageroots$
BEGIN
    IF (TG_OP = 'DELETE'
        OR NEW.id IS DISTINCT FROM OLD.id
        OR NEW.kind IS DISTINCT FROM OLD.kind
        OR NEW.holder IS DISTINCT FROM OLD.holder
        OR NEW.adopted_at IS DISTINCT FROM OLD.adopted_at
        OR (OLD.in_use AND NOT NEW.in_use)) AND NOT EXISTS (
        SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_roles r ON r.oid = c.relowner
        WHERE c.oid = TG_RELID AND r.rolname = session_user
    ) THEN
        RAISE EXCEPTION 'the record of a storage root is changed only by the owner login'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END
$storageroots$;

CREATE TRIGGER storage_roots_owner_only BEFORE UPDATE OR DELETE ON kernel.storage_roots
    FOR EACH ROW EXECUTE FUNCTION kernel.storage_roots_owner_only();
