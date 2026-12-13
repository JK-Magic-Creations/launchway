-- A table walled by kernel.wall whose check at commit was then replaced by one whose condition is never true: no write to it
-- would be checked at its commit. The end check of units refuses to start on a database that has one.
CREATE TABLE neverqueued.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('neverqueued.things');
DROP TRIGGER unit_commit ON neverqueued.things;
CREATE CONSTRAINT TRIGGER unit_commit AFTER INSERT OR UPDATE OR DELETE ON neverqueued.things DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (false) EXECUTE FUNCTION kernel.unit_commit();
