-- A table walled by kernel.wall whose mark of an insert was then replaced by one that names another table as the root: a write
-- would mark the wrong table. The end check of units refuses to start on a database that has one.
CREATE TABLE wrongroot.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('wrongroot.things');
DROP TRIGGER unit_written_insert ON wrongroot.things;
CREATE TRIGGER unit_written_insert AFTER INSERT ON wrongroot.things REFERENCING NEW TABLE AS written FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written('wrongroot.other');
