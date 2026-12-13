CREATE TABLE probe.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe.things');
DROP TRIGGER unit_commit ON probe.things; CREATE CONSTRAINT TRIGGER unit_commit AFTER INSERT OR UPDATE OR DELETE ON probe.things DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (false) EXECUTE FUNCTION kernel.unit_commit();
