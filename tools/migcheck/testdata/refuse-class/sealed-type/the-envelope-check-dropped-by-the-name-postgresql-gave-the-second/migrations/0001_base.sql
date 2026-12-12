CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    v_sealed bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CHECK (octet_length(v_sealed) <= 100000),
    CHECK (octet_length(v_sealed) >= 62 AND get_byte(v_sealed, 0) = 1)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.v_sealed IS 'class=secret; enc=sealed';
