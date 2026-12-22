-- What trying a failed step again and allowing its failure need. A failed attempt that is tried again gets a new attempt, which waits, pending,
-- until the time in due_at when the step asks for a pause. A failure the definition allows is marked on the attempt when it ends, and
-- counted on the Flight at its end. A failed attempt also says what followed it. An attempt that ended without the word of its Station says until when that Station may still run it.
-- All five are null in the rows an earlier build wrote, which means none.
ALTER TABLE pipelines.step_attempts ADD COLUMN due_at timestamptz;
ALTER TABLE pipelines.step_attempts ADD COLUMN failure_allowed_at timestamptz;
ALTER TABLE pipelines.step_attempts ADD COLUMN after_failure text;
ALTER TABLE pipelines.step_attempts ADD COLUMN may_run_until_at timestamptz;
ALTER TABLE pipelines.flights ADD COLUMN allowed_failures int4;

COMMENT ON COLUMN pipelines.step_attempts.due_at IS 'class=operational; note=when an attempt that follows a failed one is queued, for a step that waits between its attempts';
COMMENT ON COLUMN pipelines.step_attempts.failure_allowed_at IS 'class=operational; note=when the attempt failed for good with leave of the definition, so that the Flight goes on without it';
COMMENT ON COLUMN pipelines.step_attempts.after_failure IS 'class=operational; note=what followed a failed attempt: again (another attempt), used_up (it was the last the definition allows), not_asked (the definition does not repeat this cause) or deadline (another could not begin before the deadline of the Flight)';
COMMENT ON COLUMN pipelines.step_attempts.may_run_until_at IS 'class=operational; note=until when a Station that could not be asked may still run the attempt, for one that ended without its word, before which the same step is not run again';
COMMENT ON COLUMN pipelines.flights.allowed_failures IS 'class=operational; note=how many steps failed in a Flight that went on without them, counted when it ended';
