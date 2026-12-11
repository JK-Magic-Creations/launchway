CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT pk_things PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');
