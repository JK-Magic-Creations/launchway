-- A pipeline being purged: a purge marks it and a job of the module removes what it holds a page at a time, so no unit of work grows with
-- the size of the pipeline. A pipeline that is being purged is not in the trash, starts no Flight and is read as gone.
ALTER TABLE pipelines.pipelines DROP CONSTRAINT pipelines_state_check;
ALTER TABLE pipelines.pipelines ADD CONSTRAINT pipelines_state_check CHECK (state IN ('live', 'trashed', 'purging'));
ALTER TABLE pipelines.pipelines DROP CONSTRAINT pipelines_trashed_at_check;
ALTER TABLE pipelines.pipelines ADD CONSTRAINT pipelines_trashed_at_check CHECK ((state IN ('trashed', 'purging')) = (trashed_at IS NOT NULL));
