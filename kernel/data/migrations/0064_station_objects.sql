-- The objects a Station writes for an item it holds: the name the module declared for the kind of item, the fence the Station held it
-- under, and the stored object the bytes go to. An object belongs to one fence of one item: a Station that was fenced out wrote into
-- an object of its own fence, which the module never reads (it reads the objects of the item's current fence), and which is never
-- committed, so the blob part removes it when it expires. A new fence starts with no object, and a part names the object by item, name
-- and fence, never by an id the Station chooses. A growing object is written under the lease the kernel took when it made the object, so
-- a part is one append and the ledger holds no entry for it.
CREATE TABLE kernel.station_objects (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    item_id uuid NOT NULL,
    name text NOT NULL,
    fence int8 NOT NULL,
    growing bool NOT NULL,
    lease_token int8 NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    committed_at timestamptz,
    CONSTRAINT station_objects_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT station_objects_name_check CHECK (name ~ '^[a-z][a-z0-9_-]{0,63}$'),
    CONSTRAINT station_objects_fence_check CHECK (fence >= 1)
);

-- An item has one object of a name under a fence, whoever writes the first part first; the parts of an item are listed by fence.
CREATE UNIQUE INDEX station_objects_org_id_item_id_name_fence_key ON kernel.station_objects (org_id, item_id, name, fence);
CREATE INDEX station_objects_org_id_item_id_fence_idx ON kernel.station_objects (org_id, item_id, fence);

SELECT kernel.wall('kernel.station_objects');

COMMENT ON TABLE kernel.station_objects IS 'class=operational; about=the stored objects a Station wrote for an item it held, by the item, the name the module declared and the fence';
COMMENT ON COLUMN kernel.station_objects.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_objects.id IS 'class=operational; note=the id of the stored object: the growing object or the upload';
COMMENT ON COLUMN kernel.station_objects.item_id IS 'class=operational';
COMMENT ON COLUMN kernel.station_objects.name IS 'class=operational; note=a code the module declares for the kind of item, never text a Station chose';
COMMENT ON COLUMN kernel.station_objects.fence IS 'class=operational';
COMMENT ON COLUMN kernel.station_objects.growing IS 'class=operational';
COMMENT ON COLUMN kernel.station_objects.lease_token IS 'class=operational; note=the token of the lease of the growing object, which the kernel writes it under, zero for an object sent whole';
COMMENT ON COLUMN kernel.station_objects.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.station_objects.committed_at IS 'class=operational';
