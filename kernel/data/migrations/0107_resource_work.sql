-- What the runs of a resource add up to, so that a list of Projects reads sums and never the runs themselves. A module reports a run
-- in the unit that starts or ends it: the report is a row of its own, which no other report waits for, and is added into the two
-- tables of sums by whoever next holds the resource's lock, without waiting for it. A read adds the reports not yet added.
CREATE TABLE kernel.resource_reports (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    resource_id uuid NOT NULL,
    run_id uuid NOT NULL,
    run_number int8 NOT NULL,
    status text NOT NULL,
    is_on_default boolean NOT NULL,
    is_tolerated boolean NOT NULL,
    reported_at timestamptz NOT NULL,
    CONSTRAINT resource_reports_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT resource_reports_status_check CHECK (status IN ('', 'succeeded', 'failed', 'canceled')),
    CONSTRAINT resource_reports_run_number_check CHECK (run_number > 0)
);

CREATE INDEX resource_reports_org_id_resource_id_id_idx ON kernel.resource_reports (org_id, resource_id, id);

SELECT kernel.wall('kernel.resource_reports');

COMMENT ON TABLE kernel.resource_reports IS 'class=operational; about=reports of runs of a resource that are not yet added into its sums';
COMMENT ON COLUMN kernel.resource_reports.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_reports.id IS 'class=operational; note=ordered by the time it was made';
COMMENT ON COLUMN kernel.resource_reports.resource_id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_reports.run_id IS 'class=operational; note=the id the module gives the run';
COMMENT ON COLUMN kernel.resource_reports.run_number IS 'class=operational';
COMMENT ON COLUMN kernel.resource_reports.status IS 'class=operational; note=empty while the run goes on';
COMMENT ON COLUMN kernel.resource_reports.is_on_default IS 'class=operational; note=whether it ran at the default branch';
COMMENT ON COLUMN kernel.resource_reports.is_tolerated IS 'class=operational; note=whether a step failed that the run goes on after';
COMMENT ON COLUMN kernel.resource_reports.reported_at IS 'class=operational';

-- One row for each resource that has run: its newest run, and whether its default branch is failing.
CREATE TABLE kernel.resource_work (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    last_run_id uuid NOT NULL,
    last_run_number int8 NOT NULL,
    last_run_status text NOT NULL,
    last_run_at timestamptz NOT NULL,
    decided_number int8 NOT NULL,
    is_failing boolean NOT NULL,
    has_tolerated boolean NOT NULL,
    CONSTRAINT resource_work_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT resource_work_last_run_status_check CHECK (last_run_status IN ('', 'succeeded', 'failed', 'canceled'))
);

SELECT kernel.wall('kernel.resource_work');

COMMENT ON TABLE kernel.resource_work IS 'class=operational; about=the newest run of each resource and whether its default branch is failing';
COMMENT ON COLUMN kernel.resource_work.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_work.id IS 'class=operational; note=the id of the resource';
COMMENT ON COLUMN kernel.resource_work.last_run_id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_work.last_run_number IS 'class=operational';
COMMENT ON COLUMN kernel.resource_work.last_run_status IS 'class=operational';
COMMENT ON COLUMN kernel.resource_work.last_run_at IS 'class=operational';
COMMENT ON COLUMN kernel.resource_work.decided_number IS 'class=operational; note=the number of the run that last said whether it is failing';
COMMENT ON COLUMN kernel.resource_work.is_failing IS 'class=operational';
COMMENT ON COLUMN kernel.resource_work.has_tolerated IS 'class=operational';

-- How many runs of a resource ended on each day, and how many of them failed; the newest two weeks are kept.
CREATE TABLE kernel.resource_days (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    resource_id uuid NOT NULL,
    day int4 NOT NULL,
    runs int8 NOT NULL,
    failed int8 NOT NULL,
    CONSTRAINT resource_days_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT resource_days_org_id_resource_id_day_key UNIQUE (org_id, resource_id, day),
    CONSTRAINT resource_days_counts_check CHECK (runs >= 0 AND failed BETWEEN 0 AND runs)
);

SELECT kernel.wall('kernel.resource_days');

COMMENT ON TABLE kernel.resource_days IS 'class=operational; about=how many runs of each resource ended on each day and how many failed';
COMMENT ON COLUMN kernel.resource_days.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_days.id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_days.resource_id IS 'class=operational';
COMMENT ON COLUMN kernel.resource_days.day IS 'class=operational; note=the day in UTC, as days since 1970-01-01';
COMMENT ON COLUMN kernel.resource_days.runs IS 'class=operational';
COMMENT ON COLUMN kernel.resource_days.failed IS 'class=operational';
