-- The shape of what a push leaves on a Flight, checked in the table as well as by the module: the three facts of a push come together,
-- the commit is a full commit id and the ref is a branch or a tag. The rows an earlier
-- build wrote hold none of them and are proven by the file after this one.
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_trigger_shape_check CHECK (
    (trigger_event IS NULL AND trigger_commit IS NULL AND trigger_ref_kind IS NULL AND trigger_changed IS NULL)
    OR (trigger_event IS NOT NULL AND length(trigger_commit) IN (40, 64) AND trigger_ref_kind IS NOT NULL)) NOT VALID;
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_trigger_ref_kind_check CHECK (trigger_ref_kind IS NULL OR trigger_ref_kind IN ('branch', 'tag')) NOT VALID;
