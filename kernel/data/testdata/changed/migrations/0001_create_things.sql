CREATE SCHEMA probe;
CREATE TABLE probe.things (
    id uuid NOT NULL,
    name text NOT NULL,
    extra text,
    CONSTRAINT things_pkey PRIMARY KEY (id)
);
