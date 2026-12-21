-- A pipeline being purged: a purge marks it and a job of the module removes what it holds a page at a time, so no unit of work grows with
-- the size of the pipeline. A pipeline that is being purged stays in the state trashed with the time it was marked; it is not listed in the
-- trash, cannot be restored or purged again, starts no Flight and is read as gone.
ALTER TABLE pipelines.pipelines ADD COLUMN purging_at timestamptz;

COMMENT ON COLUMN pipelines.pipelines.purging_at IS 'class=operational; note=when the removal for good of the pipeline began, empty until then';
