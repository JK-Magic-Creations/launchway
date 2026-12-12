CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    v_bidx bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.v_bidx IS 'class=secret; enc=blind; blind_of=v_sealed';
