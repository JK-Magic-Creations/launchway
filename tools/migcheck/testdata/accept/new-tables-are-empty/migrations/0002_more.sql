CREATE TABLE probe.other (id uuid NOT NULL, size integer NOT NULL, doc jsonb NOT NULL, seen_at timestamptz NOT NULL DEFAULT now(), CONSTRAINT other_pkey PRIMARY KEY (id));

ALTER TABLE probe.other ADD CONSTRAINT other_size_check CHECK (size > 0);

CREATE INDEX other_size_idx ON probe.other (size);

ALTER TABLE probe.other ALTER COLUMN doc SET NOT NULL;

INSERT INTO probe.other (id, size, doc) VALUES ('00000000-0000-0000-0000-000000000001', 1, '{}');
