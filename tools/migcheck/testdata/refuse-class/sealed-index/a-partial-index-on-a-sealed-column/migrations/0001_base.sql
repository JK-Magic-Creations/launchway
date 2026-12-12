CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    w_sealed bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1)
);

SELECT kernel.wall('probe.t');
CREATE INDEX t_org_id_idx ON probe.t (org_id) WHERE w_sealed IS NOT NULL;
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=secret; enc=sealed';
