-- The statements of the evidence of the software graph (see 0089). Every one names the Organization, takes a batch as arrays where it
-- writes, and finds each row by a key.

-- name: OpenScope :execrows
-- Makes the row of a scope when it has none; a second writer of the same new scope waits for the first here.
INSERT INTO kernel.graph_scopes (org_id, id, writer, source, about_kind_name, about_key, about_id, run_number, run_commit, cursor_rank, cursor_subject, cursor_file_id, is_running, is_closed, row_count, byte_count, done_number, done_commit, failed_commit, failure)
VALUES (@org_id, @id, @writer, @source, @about_kind_name, @about_key, @about_id, 0, '', -1, '00000000-0000-0000-0000-000000000000'::uuid, '00000000-0000-0000-0000-000000000000'::uuid, false, false, 0, 0, 0, '', '', '')
ON CONFLICT DO NOTHING;

-- name: LockScope :one
-- The row of a scope, locked for the rest of the transaction: the pages of one scope are made one after the other.
SELECT run_number, run_commit, cursor_rank, cursor_subject, cursor_file_id, is_running, is_closed, row_count, byte_count, done_number, done_commit, done_at, failed_commit, failure
FROM kernel.graph_scopes WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ReadScope :one
-- How far a scope can be believed.
SELECT run_commit, is_running, is_closed, row_count, done_number, done_commit, done_at, failed_commit, failure
FROM kernel.graph_scopes WHERE org_id = @org_id AND id = @id;

-- name: SaveScope :exec
UPDATE kernel.graph_scopes SET run_number = @run_number, run_commit = @run_commit, cursor_rank = @cursor_rank, cursor_subject = @cursor_subject, cursor_file_id = @cursor_file_id,
    is_running = @is_running, is_closed = @is_closed, row_count = @row_count, byte_count = @byte_count, done_number = @done_number, done_commit = @done_commit,
    done_at = CASE WHEN @is_done_now::bool THEN now() ELSE done_at END, failed_commit = @failed_commit, failure = @failure, updated_at = now()
WHERE org_id = @org_id AND id = @id;

-- name: ListScopesOfSource :many
-- The scopes of one source of a writer, after an id (graph_scopes_org_id_writer_source_id_idx).
SELECT id, about_kind_name, about_key FROM kernel.graph_scopes
WHERE org_id = @org_id AND writer = @writer AND source = @source AND id > @after_id
ORDER BY id LIMIT @page_size::int;

-- name: ListEvidenceRange :many
-- The evidence of a scope after a position and through another, in order, at most @most rows.
SELECT id, rank, subject_id, file_id, file, kind_name, key, from_kind_name, from_key, to_kind_name, to_key, how, props::text AS props, size
FROM kernel.graph_evidence
WHERE org_id = @org_id AND scope_id = @scope_id
    AND (rank, subject_id, file_id) > (@after_rank::int2, @after_subject::uuid, @after_file::uuid)
    AND (rank, subject_id, file_id) <= (@through_rank::int2, @through_subject::uuid, @through_file::uuid)
ORDER BY rank, subject_id, file_id
LIMIT @most::int;

-- name: InsertEvidence :execrows
INSERT INTO kernel.graph_evidence (org_id, id, scope_id, rank, subject_id, file_id, file, kind_name, key, from_kind_name, from_key, to_kind_name, to_key, how, props, size)
SELECT @org_id, w.id, @scope_id, w.rank, w.subject_id, w.file_id, w.file, w.kind_name, w.key, w.from_kind_name, w.from_key, w.to_kind_name, w.to_key, w.how, w.props, w.size
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@ranks::int2[]) AS rank, unnest(@subject_ids::uuid[]) AS subject_id, unnest(@file_ids::uuid[]) AS file_id,
    unnest(@files::text[]) AS file, unnest(@kinds::text[]) AS kind_name, unnest(@keys::text[]) AS key, unnest(@from_kinds::text[]) AS from_kind_name,
    unnest(@from_keys::text[]) AS from_key, unnest(@to_kinds::text[]) AS to_kind_name, unnest(@to_keys::text[]) AS to_key, unnest(@hows::text[]) AS how,
    unnest(@props::jsonb[]) AS props, unnest(@sizes::int[]) AS size) AS w;

-- name: UpdateEvidence :execrows
-- Changes the rows that differ, and writes no other.
UPDATE kernel.graph_evidence AS e SET how = w.how, props = w.props, size = w.size
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@hows::text[]) AS how, unnest(@props::jsonb[]) AS props, unnest(@sizes::int[]) AS size) AS w
WHERE e.org_id = @org_id AND e.id = ANY (@ids::uuid[]) AND e.id = w.id AND (e.how <> w.how OR e.props <> w.props);

-- name: DeleteEvidence :execrows
DELETE FROM kernel.graph_evidence WHERE org_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: LockSubjects :execrows
-- Makes and locks the count of each subject, in the order given (the order of their ids, so two writers do not wait for each other
-- in a circle). A row stays locked until the transaction ends.
INSERT INTO kernel.graph_subjects AS s (org_id, id, holds)
SELECT @org_id, w.subject_id, 0 FROM unnest(@subject_ids::uuid[]) AS w (subject_id)
ON CONFLICT (org_id, id) DO UPDATE SET holds = s.holds;

-- name: AddSubjects :many
-- Adds to the counts locked by LockSubjects, each its delta, and answers what each is now and whether it came to nothing.
UPDATE kernel.graph_subjects AS s SET holds = s.holds + w.delta
FROM (SELECT unnest(@subject_ids::uuid[]) AS id, unnest(@deltas::bigint[]) AS delta) AS w
WHERE s.org_id = @org_id AND s.id = ANY (@subject_ids::uuid[]) AND s.id = w.id
RETURNING s.id AS subject_id, s.holds, (s.holds = 0)::bool AS is_gone;

-- name: ScopeSaysNodes :many
-- The nodes among those given that the scope has evidence of (graph_evidence_pkey), one probe for each.
SELECT w.subject_id::uuid AS subject_id FROM unnest(@subject_ids::uuid[]) AS w (subject_id)
CROSS JOIN LATERAL (
    SELECT 1 FROM kernel.graph_evidence AS e
    WHERE e.org_id = @org_id AND e.scope_id = @scope_id AND e.rank = 0 AND e.subject_id = w.subject_id
    LIMIT 1
) AS h;

-- name: DropSubjects :execrows
-- Removes the counts that came to nothing.
DELETE FROM kernel.graph_subjects WHERE org_id = @org_id AND id = ANY (@subject_ids::uuid[]) AND holds = 0;

-- name: NodesStillSaidAbout :many
-- Of the nodes given, the first that a scope of the writer still says something about
-- (graph_scopes_org_id_writer_about_id_idx), one probe for each.
SELECT w.node_id::uuid AS node_id FROM unnest(@node_ids::uuid[]) AS w (node_id)
CROSS JOIN LATERAL (
    SELECT 1 FROM kernel.graph_scopes AS s
    WHERE s.org_id = @org_id AND s.writer = @writer AND s.about_id = w.node_id AND s.row_count > 0
    LIMIT 1
) AS h
LIMIT 1;

-- name: CountScopes :one
-- How many open scopes that said something the Organization has, counted up to a bound: at most bound entries of
-- graph_scopes_org_id_id_idx, in its order.
SELECT count(*) FROM (SELECT 1 FROM kernel.graph_scopes WHERE org_id = @org_id AND NOT is_closed AND (is_running OR done_number > 0 OR row_count > 0) ORDER BY org_id, id LIMIT @bound) AS counted;

-- name: ForgetEmptyScopes :exec
-- Looks at the scopes with no evidence that have been left longest, at most @most: one whose node has held nothing
-- for the time given, is removed; the others are marked as looked at, so the next look takes others. A scope another transaction
-- holds is passed by.
WITH due AS MATERIALIZED (
    SELECT s.id, s.about_id FROM kernel.graph_scopes AS s
    WHERE s.org_id = @org_id AND s.row_count = 0 AND s.updated_at < now() - make_interval(secs => @keep_seconds::float8)
    ORDER BY s.updated_at, s.id LIMIT @most::int
    FOR UPDATE SKIP LOCKED
), seen AS MATERIALIZED (
    SELECT d.id, (h.ended_at IS NULL OR h.ended_at < now() - make_interval(secs => @keep_seconds::float8)) AS is_gone
    FROM due AS d
    LEFT JOIN LATERAL (
        SELECT n.ended_at FROM kernel.graph_nodes AS n
        WHERE n.org_id = @org_id AND n.node_id = d.about_id
        ORDER BY n.ended_at DESC
        LIMIT 1
    ) AS h ON true
), removed AS (
    DELETE FROM kernel.graph_scopes AS x WHERE x.org_id = @org_id AND x.id = ANY (ARRAY(SELECT seen.id FROM seen WHERE seen.is_gone))
)
UPDATE kernel.graph_scopes AS u SET updated_at = now() WHERE u.org_id = @org_id AND u.id = ANY (ARRAY(SELECT seen.id FROM seen WHERE NOT seen.is_gone));
