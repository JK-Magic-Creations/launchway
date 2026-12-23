-- A Flight for a pull request (docs/architecture/pipelines/delivery.md): the steps check out the change merged with its target, which is the
-- trigger_commit, and the definition is read at the tip of the target the merge was made on. The Flight is of no branch: its ref is the one the
-- merge is kept under, and the columns below say which pull request it is for. A server before this one sees a push to a branch of that name.
ALTER TABLE pipelines.flights ADD COLUMN pull_number bigint;
ALTER TABLE pipelines.flights ADD COLUMN pull_head text;
ALTER TABLE pipelines.flights ADD COLUMN pull_base text;
ALTER TABLE pipelines.flights ADD COLUMN pull_into text;

COMMENT ON COLUMN pipelines.flights.pull_number IS 'class=operational; note=the number of the pull request in its repository, none for a Flight that is for no pull request';
COMMENT ON COLUMN pipelines.flights.pull_head IS 'class=operational; note=the commit of the pull request that was merged with its target to be tested';
COMMENT ON COLUMN pipelines.flights.pull_base IS 'class=operational; note=the commit of the target branch it was merged with, where the definition is read';
COMMENT ON COLUMN pipelines.flights.pull_into IS 'class=operational; note=the name of the target branch';

ALTER TABLE pipelines.flights ADD COLUMN pull_order bigint;
ALTER TABLE pipelines.flights ADD COLUMN is_proposed boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN pipelines.flights.pull_order IS 'class=operational; note=which merge to test of the pull request the Flight is of, a later one is higher';
COMMENT ON COLUMN pipelines.flights.is_proposed IS 'class=operational; note=the definition is the one the pull request brings and not that of the target branch, so nothing rests on how the Flight ends';
