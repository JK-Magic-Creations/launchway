-- The item of the Stations' queue that reads the definition of a Flight. A Flight that is canceled before its definition was read takes the
-- item out of the queue, so that no Station reads a repository for nothing. It is empty for a Flight an earlier build started, whose item
-- a Station is refused.
ALTER TABLE pipelines.flights ADD COLUMN plan_item_id uuid;

COMMENT ON COLUMN pipelines.flights.plan_item_id IS 'class=operational; note=the queue item that reads the definition of the Flight, empty for one an earlier build started';
