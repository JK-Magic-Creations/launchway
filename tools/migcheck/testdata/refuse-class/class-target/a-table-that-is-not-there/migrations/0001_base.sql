CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    v text NOT NULL,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=operational; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.v IS 'class=operational';
COMMENT ON TABLE probe.ghost IS 'class=operational; about=nothing';
