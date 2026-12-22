-- A Flight that runs again what another ran. It has a number, a starter and steps of its own, and names the Flight it repeats. What the
-- first one was for stays: event is what started that one (a push, say), which the conditions of the steps and the rules of the Stations
-- read; it is empty for a Flight whose own start says it. secrets_withheld is why the steps are given no secrets whatever the ref rule says: a commit that was taken
-- off a branch is not given the secrets of the branch by a repeat. A step that was taken over did not run in this Flight: it names the
-- Flight it ran in, whose log and artifacts it shows. image_pin is the digest a step ran in before, which the repeat runs in too.
ALTER TABLE pipelines.flights ADD COLUMN event text;
ALTER TABLE pipelines.flights ADD COLUMN rerun_of uuid;
ALTER TABLE pipelines.flights ADD COLUMN rerun_of_number bigint;
ALTER TABLE pipelines.flights ADD COLUMN secrets_withheld text;
ALTER TABLE pipelines.step_attempts ADD COLUMN taken_from uuid;
ALTER TABLE pipelines.step_attempts ADD COLUMN taken_from_number bigint;
ALTER TABLE pipelines.step_attempts ADD COLUMN image_pin text;

COMMENT ON COLUMN pipelines.flights.event IS 'class=operational; note=push or manual, what started the Flight that this one repeats, empty when this one repeats none';
COMMENT ON COLUMN pipelines.flights.rerun_of IS 'class=operational; note=the id of the Flight this one repeats, none for one that repeats none';
COMMENT ON COLUMN pipelines.flights.rerun_of_number IS 'class=operational; note=the number of the Flight this one repeats';
COMMENT ON COLUMN pipelines.flights.secrets_withheld IS 'class=operational; note=a code for why no step of the Flight is given a secret, decided when it was started';
COMMENT ON COLUMN pipelines.step_attempts.taken_from IS 'class=operational; note=the id of the Flight the step ran in, none for a step of this Flight itself';
COMMENT ON COLUMN pipelines.step_attempts.taken_from_number IS 'class=operational; note=the number of the Flight the step ran in';
COMMENT ON COLUMN pipelines.step_attempts.image_pin IS 'class=operational; note=the digest of the image the step ran in before, which this attempt runs in too';
