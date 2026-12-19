CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL,
    other text NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT things_kind_check CHECK (kind IN ('a', 'b'))
);

SELECT kernel.wall('probe.things');
