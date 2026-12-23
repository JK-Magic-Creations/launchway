-- Why the log of an attempt ends before its step did, when its Station was not lost: the server took no more of it. It is null in the rows an
-- earlier build wrote and for a log a lost Station left.
ALTER TABLE pipelines.step_attempts ADD COLUMN log_cut_cause text;

COMMENT ON COLUMN pipelines.step_attempts.log_cut_cause IS 'class=operational; note=why the server took no more of a log its Station still sent: quota, size, parts, checksum or other, and none for a log that is whole or whose Station was lost';
