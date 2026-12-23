-- A Flight of the pipeline __PIPELINE__ that ended less than half a second before a day ended.
INSERT INTO pipelines.flights (org_id, id, pipeline_id, number, status, ref, ref_kind, started_by_kind, started_by, deadline_at, finished_at)
VALUES (current_setting('launchway.org')::uuid, '0192a3b4-0003-7000-8000-000000000001', '__PIPELINE__', 1, 'succeeded', 'main', 'branch', 'person',
    '0192a3b4-aaaa-7000-8000-000000000001', '2026-01-02 03:00:00+00', '2026-01-01 23:59:59.6+00');
