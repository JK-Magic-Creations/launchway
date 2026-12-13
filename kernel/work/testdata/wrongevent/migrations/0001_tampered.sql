-- A table walled by kernel.wall whose mark of a delete was then replaced by one that fires on an insert: a delete would leave
-- no mark. The end check of units refuses to start on a database that has one.
CREATE TABLE wrongevent.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('wrongevent.things');
DROP TRIGGER unit_written_delete ON wrongevent.things;
CREATE TRIGGER unit_written_delete AFTER INSERT ON wrongevent.things REFERENCING NEW TABLE AS written FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written('wrongevent.things');
