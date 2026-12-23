-- How the items of a step that is divided were dealt to its parts in a Flight: made once, from the list of the first part that has one, and
-- the same for every part and every attempt after it. A repeat of a Flight has a row of its own with the same division.
CREATE TABLE pipelines.step_splits (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    flight_id uuid NOT NULL,
    step text NOT NULL,
    parts int4 NOT NULL,
    items int4 NOT NULL,
    bytes int4 NOT NULL,
    items_key text NOT NULL,
    dealt_by text NOT NULL,
    dealt jsonb NOT NULL,
    part_items int4[] NOT NULL,
    part_ms int8[] NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT step_splits_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT step_splits_flight_id_fkey FOREIGN KEY (org_id, flight_id) REFERENCES pipelines.flights (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT step_splits_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT step_splits_counts_check CHECK (parts BETWEEN 1 AND 1000 AND items BETWEEN 1 AND 100000 AND bytes >= 1),
    CONSTRAINT step_splits_digest_check CHECK (items_key ~ '^[0-9a-f]{64}$'),
    CONSTRAINT step_splits_dealt_by_check CHECK (dealt_by IN ('time', 'name')),
    CONSTRAINT step_splits_dealt_check CHECK (jsonb_typeof(dealt) = 'array' AND octet_length(dealt::text) <= 4194304)
);

-- A step is divided once in a Flight.
CREATE UNIQUE INDEX step_splits_org_id_flight_id_step_key ON pipelines.step_splits (org_id, flight_id, step);
-- The last division of a step in the Flights of a pipeline, which says how many parts the next one needs.
CREATE INDEX step_splits_org_id_pipeline_id_step_id_idx ON pipelines.step_splits (org_id, pipeline_id, step, id);

SELECT kernel.wall('pipelines.step_splits');

COMMENT ON TABLE pipelines.step_splits IS 'class=operational; about=which part of a divided step got which items in a Flight';
COMMENT ON COLUMN pipelines.step_splits.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_splits.id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_splits.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_splits.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_splits.step IS 'class=operational; note=the name of the step in the file, without the number of a part';
COMMENT ON COLUMN pipelines.step_splits.parts IS 'class=operational; note=how many parts there are';
COMMENT ON COLUMN pipelines.step_splits.items IS 'class=operational; note=how many items the list named';
COMMENT ON COLUMN pipelines.step_splits.bytes IS 'class=operational; note=how long the list was, one line for each item: all divisions of a Flight together are bounded by it';
COMMENT ON COLUMN pipelines.step_splits.items_key IS 'class=operational; note=the same for the same items: a digest of their names in order, which the list of every part must give';
COMMENT ON COLUMN pipelines.step_splits.dealt_by IS 'class=operational; note=time when earlier runs said how long an item takes, else name';
COMMENT ON COLUMN pipelines.step_splits.dealt IS 'class=operational; note=for each part its items and how long they should take';
COMMENT ON COLUMN pipelines.step_splits.part_items IS 'class=operational; note=how many items each part has, written with dealt so that a list of divisions does not read the items';
COMMENT ON COLUMN pipelines.step_splits.part_ms IS 'class=operational; note=how long each part should take in milliseconds, written with dealt for the same reason';
COMMENT ON COLUMN pipelines.step_splits.created_at IS 'class=operational';

-- How long an item of a divided step takes, from the test results of the runs before. The item is kept as a digest: the list of a run names it.
CREATE TABLE pipelines.split_times (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    step text NOT NULL,
    item_key text NOT NULL,
    mean_ms int8 NOT NULL,
    runs int4 NOT NULL,
    seen_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT split_times_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT split_times_pipeline_id_fkey FOREIGN KEY (org_id, pipeline_id) REFERENCES pipelines.pipelines (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT split_times_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT split_times_key_check CHECK (item_key ~ '^[0-9a-f]{32}$'),
    CONSTRAINT split_times_counts_check CHECK (mean_ms >= 0 AND runs >= 1)
);

-- An item of a step has one time, which a run finds by these four.
CREATE UNIQUE INDEX split_times_org_id_pipeline_id_step_item_key_key ON pipelines.split_times (org_id, pipeline_id, step, item_key);
-- The times of a pipeline no run saw for long, of whatever step: they are removed a batch at a time.
CREATE INDEX split_times_org_id_pipeline_id_seen_at_idx ON pipelines.split_times (org_id, pipeline_id, seen_at);

SELECT kernel.wall('pipelines.split_times');

COMMENT ON TABLE pipelines.split_times IS 'class=operational; about=how long the items of a divided step take';
COMMENT ON COLUMN pipelines.split_times.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.split_times.id IS 'class=operational';
COMMENT ON COLUMN pipelines.split_times.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.split_times.step IS 'class=operational; note=the name of the step in the file';
COMMENT ON COLUMN pipelines.split_times.item_key IS 'class=operational; note=the same for the same item in every run: a digest of its line in the list';
COMMENT ON COLUMN pipelines.split_times.mean_ms IS 'class=operational; note=the mean of the runs, where a new run counts for a quarter';
COMMENT ON COLUMN pipelines.split_times.runs IS 'class=operational; note=how many runs timed it';
COMMENT ON COLUMN pipelines.split_times.seen_at IS 'class=operational; note=when a run timed it last';

-- Two reports of a part can be compared, to find a test that is flaky, only when the part had the same items.
ALTER TABLE pipelines.test_reports ADD COLUMN items_key text;
COMMENT ON COLUMN pipelines.test_reports.items_key IS 'class=operational; note=the same for the same items: a digest of those of the part the tests ran in, none for a step that is not divided';
