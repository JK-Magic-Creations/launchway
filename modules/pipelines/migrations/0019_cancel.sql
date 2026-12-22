-- Who canceled a Flight, when and for what. A Flight whose steps still run when it is canceled stays open until each has stopped, so what
-- asked for the cancel is kept apart from the cause the Flight ends with. The columns are empty for a Flight nobody canceled, and for one
-- that an earlier build ended.
ALTER TABLE pipelines.flights ADD COLUMN cancel_requested_at timestamptz;
ALTER TABLE pipelines.flights ADD COLUMN cancel_requested_by_kind text;
ALTER TABLE pipelines.flights ADD COLUMN cancel_requested_by uuid;
ALTER TABLE pipelines.flights ADD COLUMN cancel_cause text;

COMMENT ON COLUMN pipelines.flights.cancel_requested_at IS 'class=operational; note=when the cancel was asked for, the first time';
COMMENT ON COLUMN pipelines.flights.cancel_requested_by_kind IS 'class=operational; note=the kind of the principal that asked for the cancel, system for a deadline';
COMMENT ON COLUMN pipelines.flights.cancel_requested_by IS 'class=operational; note=the id of the principal that asked for the cancel';
COMMENT ON COLUMN pipelines.flights.cancel_cause IS 'class=operational; note=a code for what the cancel is for, such as canceled or deadline, which the Flight ends with once its steps have stopped';
