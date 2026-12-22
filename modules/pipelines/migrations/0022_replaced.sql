-- A Flight of a push that a newer push to the same branch replaced names the Flight that took its place, for a pipeline whose file asks for it
-- (supersede). Its cancel says the rest: when, and that it was for this.
ALTER TABLE pipelines.flights ADD COLUMN replaced_by uuid;
ALTER TABLE pipelines.flights ADD COLUMN replaced_by_number bigint;

COMMENT ON COLUMN pipelines.flights.replaced_by IS 'class=operational; note=the id of the Flight of a newer push for which this one was canceled, none for any other';
COMMENT ON COLUMN pipelines.flights.replaced_by_number IS 'class=operational; note=the number of the Flight for which this one was canceled';
