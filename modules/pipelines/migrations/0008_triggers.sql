-- The hosted repository a pipeline is linked to, and what a Flight that a push started remembers of the push. The link is the id of a
-- repository of the Git module in the same Organization, kept as a plain id: the module keeps its records apart, so a link to a
-- repository that does not exist never matches a push. A Flight that a push started keeps the id of the push's event (the one push
-- starts one Flight of a pipeline, however often the event is delivered), the commit the push moved the ref to (the Station reads the
-- definition at that commit), whether the ref is a branch or a tag, and the paths the push changed; the paths are null when the server
-- could not list them, which a filter on paths reads as matching every path.
ALTER TABLE pipelines.pipelines ADD COLUMN repository_id uuid;
ALTER TABLE pipelines.flights ADD COLUMN trigger_event uuid;
ALTER TABLE pipelines.flights ADD COLUMN trigger_commit text;
ALTER TABLE pipelines.flights ADD COLUMN trigger_ref_kind text;
ALTER TABLE pipelines.flights ADD COLUMN trigger_changed text[];

COMMENT ON COLUMN pipelines.pipelines.repository_id IS 'class=operational; note=the id of the hosted repository whose pushes start the pipeline, none for a pipeline that only people start';
COMMENT ON COLUMN pipelines.flights.trigger_event IS 'class=operational; note=the id of the push event that started the Flight, none for a Flight a person or a service started';
COMMENT ON COLUMN pipelines.flights.trigger_commit IS 'class=operational; note=the commit a push moved the ref to, which the definition is read at';
COMMENT ON COLUMN pipelines.flights.trigger_ref_kind IS 'class=operational; note=branch or tag, what the pushed ref is';
COMMENT ON COLUMN pipelines.flights.trigger_changed IS 'class=operational; note=the paths the push changed, in order, or null when the server could not list them';
