-- A job whose payload cannot be opened for a cause that is not the job's (the key service is down, refuses, or a key was rotated
-- a moment ago) is held back, not parked. These say so, for a person looking: how many times it was held, since when, and why, as
-- one of a few fixed words. They hold nothing of the payload or of a key.
ALTER TABLE kernel.jobs
    ADD COLUMN holds int4 NOT NULL DEFAULT 0,
    ADD COLUMN first_held_at timestamptz,
    ADD COLUMN hold_reason text;

COMMENT ON COLUMN kernel.jobs.holds IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.first_held_at IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.hold_reason IS 'class=operational; note=why a job is held back, one of the kernel words';
