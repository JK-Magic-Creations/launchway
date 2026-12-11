CREATE SCHEMA probe;

CREATE TABLE probe.things (
    id uuid NOT NULL,
    name text NOT NULL,
    note text,
    CONSTRAINT things_pkey PRIMARY KEY (id)
);

CREATE INDEX things_name_idx ON probe.things (name);
