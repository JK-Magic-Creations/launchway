CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_ref uuid NOT NULL,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_other_ref_fkey FOREIGN KEY (org_id, other_ref) REFERENCES probe.t (org_id, id)
);
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.other_ref IS 'class=secret; enc=ref';
