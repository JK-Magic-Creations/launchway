-- The steps of a Flight may run on different pools of Stations, so each attempt keeps the pool it was queued for: it says where the step
-- ran long after the queue's item is gone, and it is what is checked again when a Station reads the step. Null in the rows an earlier
-- build wrote and in an attempt that was never queued.
ALTER TABLE pipelines.step_attempts ADD COLUMN pool_id uuid;

COMMENT ON COLUMN pipelines.step_attempts.pool_id IS 'class=operational; note=the pool of Stations the attempt was queued for';
