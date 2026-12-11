CREATE SCHEMA probe;

CREATE TABLE probe.things (
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (id)
);
