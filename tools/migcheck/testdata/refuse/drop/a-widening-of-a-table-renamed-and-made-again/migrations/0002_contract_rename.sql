ALTER TABLE probe.things RENAME TO old_things;
CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL,
    other text NOT NULL,
    CONSTRAINT things_pkey2 PRIMARY KEY (org_id, id),
    CONSTRAINT things_kind_check2 CHECK (kind = kind)
);
SELECT kernel.wall('probe.things');
