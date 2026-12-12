CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    e_bidx bytea NOT NULL,
    w_sealed bytea,
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1),
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id, e_bidx)
);
COMMENT ON TABLE probe.t IS 'class=personal; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.e_bidx IS 'class=personal; enc=blind; blind_of=w_sealed; purpose=signing in; retention=30d';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=personal; enc=sealed; purpose=signing in; retention=30d';
