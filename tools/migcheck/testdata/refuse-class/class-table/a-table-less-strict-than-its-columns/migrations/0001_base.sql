CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    v_ref uuid NOT NULL,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=operational; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.v_ref IS 'class=personal; enc=ref; purpose=reaching a person; retention=30d';
