-- A Flight for a pull request (docs/architecture/pipelines/delivery.md): the steps check out the change merged with its target, which is the
-- trigger_commit, and the definition is read at the tip of the target the merge was made on. The Flight is of no branch: its ref is the one the
-- merge is kept under, and the column says which pull request it is for. A server before this one sees a push to a branch of that name.
--   number, head, base, into  the pull request in its repository, the commit of it that was merged, the commit of the target it was merged
--                             with and the target's name
--   order                     which merge to test of the pull request it is, a later one is higher
--   proposed                  the definition is the one the pull request brings, so nothing rests on how the Flight ends
--   lane                      what newer Flights replace older ones in: the pull request, and apart from it its proposed definition
ALTER TABLE pipelines.flights ADD COLUMN pull jsonb;

COMMENT ON COLUMN pipelines.flights.pull IS 'class=operational; note=the pull request the Flight is for: its number, commits, target branch and order, and whether the definition is its own';
