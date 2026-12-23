-- Until when the clean-up of a canceled Flight may run: the steps that run always. Null for a Flight that was not canceled, and in the rows an
-- earlier build wrote, which has no such steps.
ALTER TABLE pipelines.flights ADD COLUMN clean_up_ends_at timestamptz;

COMMENT ON COLUMN pipelines.flights.clean_up_ends_at IS 'class=operational; note=until when the steps of a canceled Flight that run always may run, none for one that was not canceled';
