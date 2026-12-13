CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');
CREATE OR REPLACE TRIGGER unit_written_update AFTER INSERT ON probe.things REFERENCING NEW TABLE AS written FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written('probe.things');
