-- What orders the pushes that start Flights, and which push was skipped for a pipeline. A Flight that a push started keeps the id of the
-- push and the number it was given, taken in the unit that recorded it: a newer push to a ref replaces an older one that still waits, never the other
-- way round, however the jobs of the two are delivered. A skipped push is kept once for each pipeline (its event), so a job that is
-- delivered again does not record the skip a second time.
ALTER TABLE pipelines.flights ADD COLUMN trigger_push uuid;
ALTER TABLE pipelines.flights ADD COLUMN trigger_push_order bigint;

COMMENT ON COLUMN pipelines.flights.trigger_push IS 'class=operational; note=the id of the push that started the Flight, the same for every ref of one push';
COMMENT ON COLUMN pipelines.flights.trigger_push_order IS 'class=operational; note=the number the push was given in its Organization, which orders it against another push to the same ref';

CREATE TABLE pipelines.push_skips (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    event_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT push_skips_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT push_skips_event_key UNIQUE (org_id, pipeline_id, event_id),
    CONSTRAINT push_skips_pipeline_id_fkey FOREIGN KEY (org_id, pipeline_id) REFERENCES pipelines.pipelines (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE
);

SELECT kernel.wall('pipelines.push_skips');

COMMENT ON TABLE pipelines.push_skips IS 'class=operational; about=the pushes that started no Flight of a pipeline, one row for each, so that the skip is recorded once however often the job is delivered';
COMMENT ON COLUMN pipelines.push_skips.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.push_skips.id IS 'class=operational';
COMMENT ON COLUMN pipelines.push_skips.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.push_skips.event_id IS 'class=operational; note=the id of the signal of the push';
COMMENT ON COLUMN pipelines.push_skips.created_at IS 'class=operational';
