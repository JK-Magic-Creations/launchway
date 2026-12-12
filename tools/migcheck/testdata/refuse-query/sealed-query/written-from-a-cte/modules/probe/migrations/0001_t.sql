CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    n int4 NOT NULL DEFAULT 0,
    w_sealed bytea,
    k_wrapped bytea,
    e_bidx bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=secret; about=a table for the query rules';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.n IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=secret; enc=sealed';
COMMENT ON COLUMN probe.t.k_wrapped IS 'class=secret; enc=wrapped';
COMMENT ON COLUMN probe.t.e_bidx IS 'class=secret; enc=blind; blind_of=w_sealed';
