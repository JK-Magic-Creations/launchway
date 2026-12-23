-- What an Organization holds before repositories and pipelines had places: 160 repositories, one of them in the trash, and 59
-- pipelines, of which all but nine follow a repository. Only columns of the earlier build are written.
INSERT INTO git.servers (org_id, id, name, name_key, run_by, state, is_default)
VALUES (current_setting('launchway.org')::uuid, '0192a3b4-9999-7000-8000-000000000001', 'platform', 'platform', 'platform', 'ready', true);

INSERT INTO git.repositories (org_id, id, name, name_key, visibility, default_branch, git_server_id, state, trashed_at)
SELECT current_setting('launchway.org')::uuid, ('0192a3b4-0001-7000-8000-' || lpad(i::text, 12, '0'))::uuid, 'repository-' || i,
       convert_to('repository-' || i, 'UTF8'), CASE WHEN i IN (2, 3) THEN 'public' WHEN i = 4 THEN 'internal' ELSE 'private' END, 'main', '0192a3b4-9999-7000-8000-000000000001',
       CASE WHEN i = 160 THEN 'trashed' ELSE 'live' END, CASE WHEN i = 160 THEN now() END
FROM generate_series(1, 160) AS i;

INSERT INTO pipelines.pipelines (org_id, id, name, name_key, repository_url, default_branch, definition_path)
SELECT current_setting('launchway.org')::uuid, ('0192a3b4-0002-7000-8000-' || lpad(i::text, 12, '0'))::uuid, 'pipeline-' || i,
       convert_to('pipeline-' || i, 'UTF8'), 'https://git.example.test/acme/repository-' || i, 'main', '.launchway/pipeline.yaml'
FROM generate_series(1, 59) AS i;

UPDATE pipelines.pipelines SET repository_id = ('0192a3b4-0001-7000-8000-' || right(id::text, 12))::uuid
WHERE right(id::text, 12)::bigint <= 50;

-- The first pipeline ran: a failed run of the default branch, then one of another branch that succeeded, and one going on.
INSERT INTO pipelines.flights (org_id, id, pipeline_id, number, status, ref, ref_kind, started_by_kind, started_by, deadline_at, finished_at)
SELECT current_setting('launchway.org')::uuid, ('0192a3b4-0003-7000-8000-' || lpad(i::text, 12, '0'))::uuid, '0192a3b4-0002-7000-8000-000000000001', i,
       CASE i WHEN 1 THEN 'failed' WHEN 2 THEN 'succeeded' ELSE 'running' END, CASE i WHEN 2 THEN 'topic' ELSE 'main' END, 'branch', 'person',
       '0192a3b4-aaaa-7000-8000-000000000001', now() + interval '1 day', CASE WHEN i < 3 THEN now() - interval '1 hour' END
FROM generate_series(1, 3) AS i;
