-- A pool that takes only what it lists goes by where the definition of a Flight was read from, not only by where the pipeline reads from
-- now: between the two somebody may have pointed the pipeline elsewhere and back. Both are set when a Station is given the Flight's plan
-- item and copied to a repeat that runs the same definition. Null in the Flights of an earlier build and in one no Station has read.
--   flights.read_source      the address, repository link, file and default branch the plan work named; empty when two plan works of the
--                            Flight named different ones, which is no source a pool lists
--   flights.read_repository  the linked repository, when the address was that repository's own at that moment
ALTER TABLE pipelines.flights ADD COLUMN read_source text;
ALTER TABLE pipelines.flights ADD COLUMN read_repository uuid;

COMMENT ON COLUMN pipelines.flights.read_source IS 'class=operational; note=where the definition was read from: address, repository link, file and default branch';
COMMENT ON COLUMN pipelines.flights.read_repository IS 'class=operational; note=the hosted repository whose own address the definition was read from';
