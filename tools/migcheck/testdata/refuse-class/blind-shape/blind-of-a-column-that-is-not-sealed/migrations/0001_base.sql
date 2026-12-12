CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    w_sealed bytea,
    w_bidx bytea,
    x text,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=personal; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=personal; enc=sealed; purpose=signing in; retention=30d';
COMMENT ON COLUMN probe.t.w_bidx IS 'class=personal; enc=blind; blind_of=x; purpose=signing in; retention=30d';
COMMENT ON COLUMN probe.t.x IS 'class=operational';
