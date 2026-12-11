CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    status text NOT NULL CONSTRAINT things_status_check CHECK (length(status) < 10),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');
