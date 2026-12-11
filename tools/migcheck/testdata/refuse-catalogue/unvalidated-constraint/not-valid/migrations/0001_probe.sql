CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

ALTER TABLE probe.things ADD CONSTRAINT things_name_check CHECK (length(name) < 10) NOT VALID;

SELECT kernel.wall('probe.things');
