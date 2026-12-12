CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    o_object text,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=customer-content; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.o_object IS 'class=customer-content; enc=blob; store=lesser';
