CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    k_wrapped bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.k_wrapped IS 'class=secret; enc=wrapped';
