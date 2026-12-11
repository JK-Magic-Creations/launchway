CREATE TABLE probe.other (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    size integer NOT NULL,
    doc jsonb NOT NULL DEFAULT '{}',
    seen_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT other_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT other_size_check CHECK (size > 0)
);

CREATE INDEX other_org_id_size_idx ON probe.other (org_id, size);

ALTER TABLE probe.other ALTER COLUMN doc SET NOT NULL;

SELECT kernel.wall('probe.other');

COMMENT ON TABLE probe.other IS 'a table';

COMMENT ON COLUMN probe.other.size IS 'a column';
