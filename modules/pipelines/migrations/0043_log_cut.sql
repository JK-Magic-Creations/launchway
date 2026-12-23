-- When the server ended the log of an attempt itself, because the Station that wrote it was lost: it is kept as far as it was received.
ALTER TABLE pipelines.step_attempts ADD COLUMN log_cut_at timestamptz;

COMMENT ON COLUMN pipelines.step_attempts.log_cut_at IS 'class=operational; note=when the server ended the log because its Station was lost, so that its end may be missing, and none for a log its Station ended';
