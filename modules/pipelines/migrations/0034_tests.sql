-- What the test result files of a step attempt say: how many tests ended each way, the list of every test as one stored object, and the files
-- that could not be read. One row for each attempt whose step names test results. A repeat that takes a step over has a row of its own that
-- names the attempt the tests ran in, which is the one that holds the stored list and the tests that did not succeed.
CREATE TABLE pipelines.test_reports (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    flight_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    ran_attempt_id uuid NOT NULL,
    step text NOT NULL,
    attempt int4 NOT NULL,
    revision text NOT NULL,
    object_id uuid,
    bytes int8 NOT NULL,
    files int4 NOT NULL,
    total int4 NOT NULL,
    passed int4 NOT NULL,
    failed int4 NOT NULL,
    errored int4 NOT NULL,
    skipped int4 NOT NULL,
    flaky int4 NOT NULL,
    listed int4 NOT NULL,
    duration_ms int8 NOT NULL,
    is_complete boolean NOT NULL,
    problems jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT test_reports_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT test_reports_attempt_id_fkey FOREIGN KEY (org_id, attempt_id) REFERENCES pipelines.step_attempts (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT test_reports_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT test_reports_counts_check CHECK (files >= 0 AND passed >= 0 AND failed >= 0 AND errored >= 0 AND skipped >= 0 AND total = passed + failed + errored + skipped
        AND flaky BETWEEN 0 AND passed AND listed BETWEEN 0 AND total AND duration_ms >= 0 AND bytes >= 0),
    CONSTRAINT test_reports_problems_check CHECK (jsonb_typeof(problems) = 'array' AND octet_length(problems::text) <= 65536)
);

-- An attempt has one report, and the reports of a Flight are listed by step and attempt.
CREATE UNIQUE INDEX test_reports_org_id_flight_id_step_attempt_key ON pipelines.test_reports (org_id, flight_id, step, attempt);
-- The attempt of a report, for the foreign key.
CREATE INDEX test_reports_org_id_attempt_id_idx ON pipelines.test_reports (org_id, attempt_id);
-- The runs of a step at one commit, which say whether a test that failed also passed there.
CREATE INDEX test_reports_org_id_pipeline_id_revision_step_idx ON pipelines.test_reports (org_id, pipeline_id, revision, step);

SELECT kernel.wall('pipelines.test_reports');

COMMENT ON TABLE pipelines.test_reports IS 'class=operational; about=how the tests of a step attempt ended, by the result files the step wrote';
COMMENT ON COLUMN pipelines.test_reports.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.attempt_id IS 'class=operational; note=the attempt that shows the report';
COMMENT ON COLUMN pipelines.test_reports.ran_attempt_id IS 'class=operational; note=the attempt the tests ran in: another one when the step was taken over by a repeat';
COMMENT ON COLUMN pipelines.test_reports.step IS 'class=operational; note=the name of the step, as the attempt names it';
COMMENT ON COLUMN pipelines.test_reports.attempt IS 'class=operational; note=the number of the attempt';
COMMENT ON COLUMN pipelines.test_reports.revision IS 'class=operational; note=the commit the tests ran at';
COMMENT ON COLUMN pipelines.test_reports.object_id IS 'class=operational; note=the stored object that holds the list of all tests, none when it was not kept';
COMMENT ON COLUMN pipelines.test_reports.bytes IS 'class=operational; note=how many bytes the stored list holds';
COMMENT ON COLUMN pipelines.test_reports.files IS 'class=operational; note=how many result files were read';
COMMENT ON COLUMN pipelines.test_reports.total IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.passed IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.failed IS 'class=operational; note=tests with an assertion that did not hold';
COMMENT ON COLUMN pipelines.test_reports.errored IS 'class=operational; note=tests that could not run to their end';
COMMENT ON COLUMN pipelines.test_reports.skipped IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.flaky IS 'class=operational; note=tests that passed only when their tool tried them again, counted among the passed';
COMMENT ON COLUMN pipelines.test_reports.listed IS 'class=operational; note=how many tests the stored list holds';
COMMENT ON COLUMN pipelines.test_reports.duration_ms IS 'class=operational';
COMMENT ON COLUMN pipelines.test_reports.is_complete IS 'class=operational; note=every file was read whole and every test that did not succeed has a row, so that a test without one succeeded or was skipped';
COMMENT ON COLUMN pipelines.test_reports.problems IS 'class=operational; note=the files that could not be read, or not whole, and why';
COMMENT ON COLUMN pipelines.test_reports.created_at IS 'class=operational';

-- A test that failed, could not run, or passed only when it was tried again. The tests that simply passed are in the stored list alone, so that
-- the rows grow with what goes wrong and not with every run.
CREATE TABLE pipelines.test_failures (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    flight_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    step text NOT NULL,
    revision text NOT NULL,
    test_key text NOT NULL,
    suite text NOT NULL,
    name text NOT NULL,
    file text NOT NULL,
    variant text NOT NULL,
    status text NOT NULL,
    duration_ms int8 NOT NULL,
    message_sealed bytea NOT NULL,
    is_flaky boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT test_failures_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT test_failures_attempt_id_fkey FOREIGN KEY (org_id, attempt_id) REFERENCES pipelines.step_attempts (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT test_failures_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT test_failures_key_check CHECK (test_key ~ '^[0-9a-f]{32}$'),
    CONSTRAINT test_failures_text_check CHECK (octet_length(suite) <= 1000 AND octet_length(name) BETWEEN 1 AND 1000 AND octet_length(file) <= 500 AND octet_length(variant) <= 100),
    CONSTRAINT test_failures_status_check CHECK (status IN ('failed', 'errored', 'passed')),
    CONSTRAINT test_failures_duration_check CHECK (duration_ms >= 0),
    CONSTRAINT test_failures_message_sealed_check CHECK (octet_length(message_sealed) >= 62 AND get_byte(message_sealed, 0) = 1)
);

-- The tests of an attempt, for the foreign key and the list of a Flight.
CREATE INDEX test_failures_org_id_attempt_id_id_idx ON pipelines.test_failures (org_id, attempt_id, id);
-- The failures of a pipeline, newest first (an id rises with the time), and those of one test of it.
CREATE INDEX test_failures_org_id_pipeline_id_id_idx ON pipelines.test_failures (org_id, pipeline_id, id);
CREATE INDEX test_failures_org_id_pipeline_id_test_key_id_idx ON pipelines.test_failures (org_id, pipeline_id, test_key, id);
-- The failures of a step at one commit, which may turn out to be flaky.
CREATE INDEX test_failures_org_id_pipeline_id_revision_step_idx ON pipelines.test_failures (org_id, pipeline_id, revision, step);

SELECT kernel.wall('pipelines.test_failures');

COMMENT ON TABLE pipelines.test_failures IS 'class=secret; about=the tests of the step attempts that did not simply pass';
COMMENT ON COLUMN pipelines.test_failures.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_failures.id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_failures.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_failures.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.test_failures.attempt_id IS 'class=operational; note=the attempt the test ran in';
COMMENT ON COLUMN pipelines.test_failures.step IS 'class=operational; note=the name of the step, as the attempt names it';
COMMENT ON COLUMN pipelines.test_failures.revision IS 'class=operational; note=the commit the test ran at';
COMMENT ON COLUMN pipelines.test_failures.test_key IS 'class=operational; note=the same for the same test in every run: a digest of its suite, name, file and variant';
COMMENT ON COLUMN pipelines.test_failures.suite IS 'class=operational; note=the suite, class or package of the test, as its report names it';
COMMENT ON COLUMN pipelines.test_failures.name IS 'class=operational; note=the name of the test, as its report names it';
COMMENT ON COLUMN pipelines.test_failures.file IS 'class=operational; note=the file of the test, empty when its report names none';
COMMENT ON COLUMN pipelines.test_failures.variant IS 'class=operational; note=what the test ran as when it runs several ways, such as a browser';
COMMENT ON COLUMN pipelines.test_failures.status IS 'class=operational; note=failed, errored, or passed for one that passed only when it was tried again';
COMMENT ON COLUMN pipelines.test_failures.duration_ms IS 'class=operational';
COMMENT ON COLUMN pipelines.test_failures.message_sealed IS 'class=secret; enc=sealed; purpose=showing why the test failed; retention=row-lifetime; note=the output of the code under test, so it is held as the strictest class a module may seal into, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN pipelines.test_failures.is_flaky IS 'class=operational; note=the test also passed at the same commit';
COMMENT ON COLUMN pipelines.test_failures.created_at IS 'class=operational';
