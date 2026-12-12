CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    n int4 NOT NULL,
    a_sealed bytea,
    a_bidx bytea NOT NULL,
    p_ref uuid,
    c_object text,
    w_wrapped bytea,
    s_sealed bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_a_sealed_check CHECK (octet_length(a_sealed) >= 62 AND get_byte(a_sealed, 0) = 1),
    CONSTRAINT t_s_sealed_check CHECK (octet_length(s_sealed) >= 62 AND get_byte(s_sealed, 0) = 1),
    CONSTRAINT t_a_bidx_check CHECK (octet_length(a_bidx) = 33)
);

SELECT kernel.wall('probe.t');

CREATE UNIQUE INDEX t_org_id_a_bidx_key ON probe.t (org_id, a_bidx);
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.n IS 'class=operational';
COMMENT ON COLUMN probe.t.a_sealed IS 'class=personal; enc=sealed; purpose=signing in; retention=30d';
COMMENT ON COLUMN probe.t.a_bidx IS 'class=personal; enc=blind; blind_of=a_sealed; purpose=signing in; retention=30d';
COMMENT ON COLUMN probe.t.p_ref IS 'class=personal; enc=ref; purpose=reaching a person at a system that holds the person; retention=row-lifetime';
COMMENT ON COLUMN probe.t.c_object IS 'class=customer-content; enc=blob; store=artifacts';
COMMENT ON COLUMN probe.t.w_wrapped IS 'class=secret; enc=wrapped';
COMMENT ON COLUMN probe.t.s_sealed IS 'class=secret; enc=sealed';
