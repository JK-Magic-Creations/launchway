CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    n int4 NOT NULL,
    w_sealed bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1),
    CONSTRAINT t_n_check CHECK (n = length(w_sealed))
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.n IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=secret; enc=sealed';
