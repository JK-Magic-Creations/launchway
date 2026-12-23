-- name: InsertTestReport :one
-- What the test results of an attempt say, once for each attempt.
INSERT INTO pipelines.test_reports (org_id, id, pipeline_id, flight_id, attempt_id, ran_attempt_id, step, attempt, revision, object_id, bytes, files, total, passed, failed,
    errored, skipped, flaky, listed, duration_ms, is_complete, problems, items_key)
SELECT a.org_id, @id, f.pipeline_id, a.flight_id, a.id, a.id, a.step, a.attempt, COALESCE(f.revision, ''), sqlc.narg('object_id'), @bytes, @files, @total, @passed, @failed,
    @errored, @skipped, @flaky, @listed, @duration_ms, @is_complete, @problems::jsonb, sqlc.narg('items_key')
FROM pipelines.step_attempts a JOIN pipelines.flights f ON f.org_id = a.org_id AND f.id = a.flight_id
WHERE a.org_id = @org_id AND a.id = @attempt_id
RETURNING *;

-- name: InsertTestFailure :execrows
-- A test of an attempt that did not simply pass.
INSERT INTO pipelines.test_failures (org_id, id, pipeline_id, flight_id, attempt_id, step, revision, test_key, suite, name, file, variant, status, duration_ms, message_sealed, is_flaky)
SELECT r.org_id, @id, r.pipeline_id, r.flight_id, r.attempt_id, r.step, r.revision, @test_key, @suite, @name, @file, @variant, @status, @duration_ms, @message_sealed, @is_flaky
FROM pipelines.test_reports r
WHERE r.org_id = @org_id AND r.id = @report_id;

-- name: MarkFlakyTests :execrows
-- Marks the failures of a step at one commit of which another run of the step at that commit says that the test did not fail there. Such a run
-- names every test that did not succeed, ran at least as many tests and skipped no more, so the test was not merely left out.
UPDATE pipelines.test_failures t SET is_flaky = true
FROM pipelines.test_reports own
WHERE t.org_id = @org_id AND t.pipeline_id = @pipeline_id AND t.revision = @revision AND t.step = @step AND NOT t.is_flaky
  AND own.org_id = t.org_id AND own.attempt_id = t.attempt_id
  AND EXISTS (SELECT 1 FROM pipelines.test_reports r
    WHERE r.org_id = t.org_id AND r.pipeline_id = t.pipeline_id AND r.revision = t.revision AND r.step = t.step AND r.items_key IS NOT DISTINCT FROM own.items_key AND r.ran_attempt_id <> t.attempt_id
      AND r.is_complete AND r.total >= own.total AND r.skipped <= own.skipped
      AND NOT EXISTS (SELECT 1 FROM pipelines.test_failures n WHERE n.org_id = r.org_id AND n.attempt_id = r.ran_attempt_id AND n.test_key = t.test_key));

-- name: TakeOverTests :execrows
-- The report of an attempt, shown by the attempt that takes it over: the tests and the stored list are those of the attempt that ran.
INSERT INTO pipelines.test_reports (org_id, id, pipeline_id, flight_id, attempt_id, ran_attempt_id, step, attempt, revision, object_id, bytes, files, total, passed, failed,
    errored, skipped, flaky, listed, duration_ms, is_complete, problems, items_key, created_at)
SELECT n.org_id, @id, r.pipeline_id, n.flight_id, n.id, r.ran_attempt_id, n.step, n.attempt, r.revision, r.object_id, r.bytes, r.files, r.total, r.passed, r.failed,
    r.errored, r.skipped, r.flaky, r.listed, r.duration_ms, r.is_complete, r.problems, r.items_key, r.created_at
FROM pipelines.test_reports r JOIN pipelines.step_attempts n ON n.org_id = r.org_id AND n.id = @attempt_id
WHERE r.org_id = @org_id AND r.attempt_id = @source_id;

-- name: ListTestReports :many
-- A page of the test reports of a Flight, by step and attempt after the place given (no step for the first page).
SELECT * FROM pipelines.test_reports WHERE org_id = @org_id AND flight_id = @flight_id
  AND (@after_step::text = '' OR (step, attempt) > (@after_step::text, @after_attempt::int))
ORDER BY step, attempt
LIMIT @page_size::int;

-- name: GetTestReport :one
-- One test report of a Flight, by its id.
SELECT * FROM pipelines.test_reports WHERE org_id = @org_id AND flight_id = @flight_id AND id = @id;

-- name: ListFlightTestFailures :many
-- A page of the tests of a Flight that did not simply pass, by step, attempt and place in the report, after the place given (no step for the first
-- page), of one step when it is named. A step that was taken over shows the tests of the attempt that ran.
SELECT r.step AS shown_step, r.attempt AS shown_attempt, t.id, t.flight_id, t.step, t.revision, t.test_key, t.suite, t.name, t.file, t.variant, t.status, t.duration_ms, t.message_sealed, t.is_flaky, t.created_at
FROM pipelines.test_reports r JOIN pipelines.test_failures t ON t.org_id = r.org_id AND t.attempt_id = r.ran_attempt_id
WHERE r.org_id = @org_id AND r.flight_id = @flight_id AND (@only_step::text = '' OR r.step = @only_step::text)
  AND (@after_step::text = '' OR (r.step, r.attempt, t.id) > (@after_step::text, @after_attempt::int, @after_id::uuid))
ORDER BY r.step, r.attempt, t.id
LIMIT @page_size::int;

-- name: ListTestFailures :many
-- A page of the tests of a pipeline that did not simply pass, newest first, before the id given (the greatest id for the first page): of one test
-- when its key is given, whose suite or name holds the text when there is one, and only the flaky ones when asked.
SELECT t.id, t.flight_id, t.step, t.revision, t.test_key, t.suite, t.name, t.file, t.variant, t.status, t.duration_ms, t.message_sealed, t.is_flaky, t.created_at, f.number AS flight_number, f.ref AS flight_ref
FROM pipelines.test_failures t JOIN pipelines.flights f ON f.org_id = t.org_id AND f.id = t.flight_id
WHERE t.org_id = @org_id AND t.pipeline_id = @pipeline_id AND t.id < @before_id::uuid
  AND (@test_key::text = '' OR t.test_key = @test_key::text)
  AND (@holds::text = '' OR position(lower(@holds::text) IN lower(t.suite || ' ' || t.name)) > 0)
  AND (NOT @only_flaky::boolean OR t.is_flaky)
ORDER BY t.id DESC
LIMIT @page_size::int;
