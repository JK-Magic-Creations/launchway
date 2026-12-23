-- The statements of the blob part. Every one runs bound to one Organization and names org_id in every table it reads or writes;
-- every one is served by an index that starts with org_id, and every one that can return many rows takes a limit. "Now" is
-- passed in (the part's clock), so a test can hold time still.

-- name: GetPlacement :one
SELECT id, kind_name, store, allowed_stores, allowed_regions, retention_days, lifetime_days, undo_ms, seal_mode, generation, updated_at
FROM kernel.blob_placements WHERE org_id = @org_id AND kind_name = @kind_name;

-- name: ListPlacements :many
SELECT id, kind_name, store, allowed_stores, allowed_regions, retention_days, lifetime_days, undo_ms, seal_mode, generation, updated_at
FROM kernel.blob_placements WHERE org_id = @org_id ORDER BY kind_name LIMIT 100;

-- name: InsertPlacement :exec
INSERT INTO kernel.blob_placements (org_id, id, kind_name, store, allowed_stores, allowed_regions, retention_days, lifetime_days, undo_ms, seal_mode, generation, created_at, updated_at)
VALUES (@org_id, @id, @kind_name, @store, @allowed_stores, @allowed_regions, @retention_days, sqlc.narg('lifetime_days'), sqlc.narg('undo_ms'), @seal_mode, 1, @now, @now);

-- name: InsertPlacementIfNone :execrows
-- The first write of a kind places it. Two writers at once make one row: the second waits for the first and then inserts nothing.
INSERT INTO kernel.blob_placements (org_id, id, kind_name, store, allowed_stores, allowed_regions, retention_days, seal_mode, generation, created_at, updated_at)
VALUES (@org_id, @id, @kind_name, @store, @allowed_stores, @allowed_regions, 0, @seal_mode, 1, @now, @now)
ON CONFLICT (org_id, kind_name) DO NOTHING;

-- name: UpdatePlacement :execrows
-- Only when nobody changed it since the caller read it: the generation is the one that was read.
UPDATE kernel.blob_placements
SET store = @store, allowed_stores = @allowed_stores, allowed_regions = @allowed_regions, retention_days = @retention_days,
    lifetime_days = sqlc.narg('lifetime_days'), undo_ms = sqlc.narg('undo_ms'), seal_mode = @seal_mode, generation = generation + 1, updated_at = @now
WHERE org_id = @org_id AND kind_name = @kind_name AND generation = @generation;

-- name: StoreHoldsLiveObjects :one
SELECT EXISTS (SELECT 1 FROM kernel.blob_objects WHERE org_id = @org_id AND kind_name = @kind_name AND store = @store AND state = 'live') AS holds;

-- name: InsertSession :exec
INSERT INTO kernel.blob_sessions (org_id, id, kind_name, state, store, store_key, upload_token, is_multipart, size, plain_size, part_size, part_count,
    seal_mode, key_version, content_digest_sealed, content_check, content_scope, is_cache, source_object_id, holder_name, holder_id, retention_days, lifetime_days, slices, slice_bytes, slice_objects,
    created_at, expires_at)
VALUES (@org_id, @id, @kind_name, 'open', @store, @store_key, sqlc.narg('upload_token'), @is_multipart, @size, @plain_size, @part_size, @part_count,
    @seal_mode, sqlc.narg('key_version'), @content_digest_sealed, @content_check, sqlc.narg('content_scope'), @is_cache, sqlc.narg('source_object_id'), @holder_name, @holder_id, @retention_days, @lifetime_days,
    @slices, @slice_bytes, @slice_objects, @now, @expires_at);

-- name: GetSession :one
SELECT * FROM kernel.blob_sessions WHERE org_id = @org_id AND id = @id;

-- name: SetUploadHandle :execrows
-- The key says which session of the id is meant: a making of a growing object begins another under the same id.
UPDATE kernel.blob_sessions SET upload_token = @upload_token
WHERE org_id = @org_id AND id = @id AND store_key = @store_key AND state = 'open' AND upload_token IS NULL;

-- name: CommitSession :execrows
-- The one statement that makes a session committed: it wins only while the session is open and its time is not up, and only for
-- the upload that was checked (the key: a session begun later under the same id is another upload).
UPDATE kernel.blob_sessions SET state = 'committed', finished_at = @now
WHERE org_id = @org_id AND id = @id AND store_key = @store_key AND state = 'open' AND expires_at > @now;

-- name: ClaimSession :execrows
-- Takes an open session to abandon it (the uploader gave up, or its time is up). After this a commit cannot win.
UPDATE kernel.blob_sessions SET state = 'closing', closed_reason = @reason
WHERE org_id = @org_id AND id = @id AND store_key = @store_key AND state = 'open' AND (@reason::text = 'aborted' OR expires_at <= @now);

-- name: FinishSession :execrows
UPDATE kernel.blob_sessions SET state = 'closed', finished_at = @now WHERE org_id = @org_id AND id = @id AND store_key = @store_key AND state = 'closing';

-- name: DeleteSession :execrows
DELETE FROM kernel.blob_sessions WHERE org_id = @org_id AND id = @id AND store_key = @store_key AND state IN ('committed', 'closed');

-- name: DeleteSessionParts :execrows
DELETE FROM kernel.blob_parts p WHERE p.org_id = @org_id AND p.session_id = @session_id
  AND EXISTS (SELECT 1 FROM kernel.blob_sessions s WHERE s.org_id = p.org_id AND s.id = p.session_id AND s.store_key = @store_key);

-- name: ClaimPart :execrows
-- Records the checksum of a part, once: the first checksum recorded for a part of a session is the one the part has, and a later
-- claim with another checksum finds the row and changes nothing. The key says which session of the id the part is of, and its row
-- is held, so a session begun later under the id is given no part of this one.
INSERT INTO kernel.blob_parts (org_id, id, session_id, part_number, size, checksum, etag, created_at)
SELECT s.org_id, @id, s.id, @part_number, @size, @checksum, @etag, @now FROM kernel.blob_sessions s
WHERE s.org_id = @org_id AND s.id = @session_id AND s.store_key = @store_key AND s.state = 'open'
FOR SHARE
ON CONFLICT (org_id, session_id, part_number) DO NOTHING;

-- name: SetPartETag :execrows
UPDATE kernel.blob_parts p SET etag = @etag
WHERE p.org_id = @org_id AND p.session_id = @session_id AND p.part_number = @part_number AND p.checksum = @checksum
  AND EXISTS (SELECT 1 FROM kernel.blob_sessions s WHERE s.org_id = p.org_id AND s.id = p.session_id AND s.store_key = @store_key AND s.state = 'open');

-- name: ListParts :many
SELECT part_number, size, checksum, etag FROM kernel.blob_parts WHERE org_id = @org_id AND session_id = @session_id ORDER BY part_number LIMIT 10001;

-- name: GetPart :one
SELECT part_number, size, checksum, etag FROM kernel.blob_parts WHERE org_id = @org_id AND session_id = @session_id AND part_number = @part_number;

-- name: InsertObject :exec
INSERT INTO kernel.blob_objects (org_id, id, kind_name, state, store, store_key, size, plain_size, checksum, checksum_alg, part_size, part_count, seal_mode,
    key_version, content_digest_sealed, content_digest_bidx, content_check, content_scope, is_cache, source_object_id, retention_ends_at, last_used_at, expires_at, created_at)
VALUES (@org_id, @id, @kind_name, 'live', @store, @store_key, @size, @plain_size, @checksum, @checksum_alg, @part_size, @part_count, @seal_mode,
    sqlc.narg('key_version'), @content_digest_sealed, sqlc.narg('content_digest_bidx'), @content_check, sqlc.narg('content_scope'), @is_cache, sqlc.narg('source_object_id'), sqlc.narg('retention_ends_at'), @now, sqlc.narg('expires_at'), @now);

-- name: GetObject :one
SELECT * FROM kernel.blob_objects WHERE org_id = @org_id AND id = @id;

-- name: LockObject :one
-- The row lock that orders a new reference or hold against a deletion: whoever has it, the other waits for its commit.
-- SKIP LOCKED: a row another request holds is not waited for; no row back for an object that exists says it is busy.
SELECT id, kind_name, state, retention_ends_at, source_object_id, quarantined_at FROM kernel.blob_objects WHERE org_id = @org_id AND id = @id FOR UPDATE SKIP LOCKED;

-- name: LockObjectShared :one
SELECT id, state FROM kernel.blob_objects WHERE org_id = @org_id AND id = @id AND state = 'live' FOR SHARE SKIP LOCKED;

-- name: ListObjects :many
-- A page of the live objects of a kind, after an id (the zero id for the first page). The sealed checksum is left out: a listing is not for opening.
SELECT o.org_id, o.id, o.kind_name, o.state, o.store, o.store_key, o.size, o.plain_size, o.checksum, o.checksum_alg, o.part_size, o.part_count, o.seal_mode,
  o.key_version, o.content_check, o.content_scope, o.is_cache, o.source_object_id, o.retention_ends_at, o.created_at
FROM kernel.blob_objects o WHERE o.org_id = @org_id AND o.kind_name = @kind_name AND o.state = 'live' AND o.id > @after
  AND EXISTS (SELECT 1 FROM kernel.blob_refs r WHERE r.org_id = @org_id AND r.object_id = o.id)
ORDER BY o.id LIMIT @page_size;

-- name: CountActiveHolds :one
SELECT count(*)::bigint AS holds FROM (SELECT 1 FROM kernel.blob_holds WHERE org_id = @org_id AND object_id = @object_id AND released_at IS NULL LIMIT 1) h;

-- name: InsertRef :exec
INSERT INTO kernel.blob_refs (org_id, id, object_id, holder_name, holder_id, created_at)
VALUES (@org_id, @id, @object_id, @holder_name, @holder_id, @now) ON CONFLICT (org_id, object_id, holder_name, holder_id) DO NOTHING;

-- name: DeleteRef :execrows
DELETE FROM kernel.blob_refs WHERE org_id = @org_id AND object_id = @object_id AND holder_name = @holder_name AND holder_id = @holder_id;

-- name: DeleteRefsOfObject :execrows
DELETE FROM kernel.blob_refs WHERE org_id = @org_id AND object_id = @object_id;

-- name: HasRef :one
SELECT EXISTS (SELECT 1 FROM kernel.blob_refs WHERE org_id = @org_id AND object_id = @object_id) AS has_ref;

-- name: InsertHold :exec
INSERT INTO kernel.blob_holds (org_id, id, object_id, holder_name, holder_id, holder_kind, placed_at)
VALUES (@org_id, @id, @object_id, @holder_name, @holder_id, @holder_kind, @now) ON CONFLICT (org_id, object_id, holder_kind, holder_name, holder_id) WHERE released_at IS NULL DO NOTHING;

-- name: ReleaseHold :execrows
UPDATE kernel.blob_holds SET released_at = @now WHERE org_id = @org_id AND object_id = @object_id AND holder_name = @holder_name AND holder_id = @holder_id AND holder_kind = @holder_kind AND released_at IS NULL;

-- name: InsertCandidate :exec
INSERT INTO kernel.blob_candidates (org_id, id, object_id, due_at, created_at) VALUES (@org_id, @id, @object_id, @due_at, @now);

-- name: TakeCandidates :many
-- The candidates that are due, a batch at a time, oldest first, skipping any another server holds.
WITH taken AS MATERIALIZED (
    SELECT c.id FROM kernel.blob_candidates c WHERE c.org_id = @org_id AND c.due_at <= @now ORDER BY c.due_at, c.id LIMIT @batch FOR UPDATE SKIP LOCKED
)
DELETE FROM kernel.blob_candidates d USING taken t WHERE d.org_id = @org_id AND d.id = t.id RETURNING d.object_id;

-- name: TombstoneObject :one
-- Called after LockObject and the checks of the references, the holds and the retention. Returns what the quota changes need.
UPDATE kernel.blob_objects SET state = 'tombstoned', tombstoned_at = @now, remove_at = @remove_at WHERE org_id = @org_id AND id = @id AND state = 'live' RETURNING size;

-- name: ClaimRemoval :one
-- Takes a tombstoned object whose grace is over, to remove its bytes.
UPDATE kernel.blob_objects SET state = 'removing' WHERE org_id = @org_id AND id = @id AND state IN ('tombstoned', 'removing') AND remove_at <= @due
RETURNING store, store_key, size, part_count;

-- name: DeleteObject :execrows
DELETE FROM kernel.blob_objects WHERE org_id = @org_id AND id = @id AND state = 'removing';

-- name: QuotaIsSet :one
SELECT count(*)::bigint AS slices FROM kernel.blob_quota_slices WHERE org_id = @org_id;

-- name: InsertSlice :exec
-- One slice of an Organization's quota the first time it takes any; one already there is left as it is.
INSERT INTO kernel.blob_quota_slices (org_id, id, slice, free_bytes, free_objects)
VALUES (@org_id, @id, @slice, @free_bytes, @free_objects) ON CONFLICT (org_id, slice) DO NOTHING;

-- name: InsertTotals :execrows
-- The totals of an Organization the first time it takes any quota: the one request that inserts them makes the slices; another at
-- the same moment waits for it at the unique key and inserts nothing.
INSERT INTO kernel.blob_quota_totals (org_id, id, used_bytes, used_objects, held_bytes, held_objects)
VALUES (@org_id, @id, 0, 0, 0, 0) ON CONFLICT (org_id) DO NOTHING;

-- name: ReserveQuota :many
-- Takes bytes and objects from the slices it can lock without waiting, all or nothing. A slice another request holds is not
-- looked at (SKIP LOCKED): the request takes what the others have, and when they do not have enough it says so (fits is false)
-- and whether it saw every slice (seen against total), which tells "over the limit" from "try again".
WITH locked AS (
    SELECT q.id, q.slice, q.free_bytes, q.free_objects FROM kernel.blob_quota_slices q WHERE q.org_id = @org_id FOR UPDATE SKIP LOCKED
), obj AS (
    SELECT slice FROM locked WHERE free_objects >= sqlc.arg(objects)::bigint ORDER BY slice LIMIT 1
), run AS (
    SELECT id, slice, free_bytes, coalesce(sum(free_bytes) OVER (ORDER BY slice ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0)::bigint AS prior FROM locked
), take AS (
    SELECT id, slice, least(free_bytes, greatest(sqlc.arg(bytes)::bigint - prior, 0))::bigint AS bytes FROM run
), verdict AS (
    SELECT (SELECT coalesce(sum(free_bytes), 0) FROM locked) >= sqlc.arg(bytes)::bigint AND EXISTS (SELECT 1 FROM obj) AS fits,
           (SELECT count(*) FROM locked)::int4 AS seen
), moved AS (
    UPDATE kernel.blob_quota_slices s
    SET free_bytes = s.free_bytes - t.bytes, free_objects = s.free_objects - CASE WHEN s.slice = (SELECT slice FROM obj) THEN sqlc.arg(objects)::bigint ELSE 0 END
    FROM take t, verdict v
    WHERE s.org_id = @org_id AND s.id = t.id AND v.fits AND (t.bytes > 0 OR s.slice = (SELECT slice FROM obj))
    RETURNING s.slice, t.bytes, CASE WHEN s.slice = (SELECT slice FROM obj) THEN sqlc.arg(objects)::bigint ELSE 0::bigint END AS objects
)
SELECT coalesce(v.fits, false)::bool AS fits, v.seen, coalesce(m.slice, -1)::int2 AS slice, coalesce(m.bytes, 0)::bigint AS bytes, coalesce(m.objects, 0)::bigint AS objects
FROM verdict v LEFT JOIN moved m ON true ORDER BY m.slice;

-- name: InsertChange :exec
INSERT INTO kernel.blob_quota_changes (org_id, id, slice, d_free_bytes, d_free_objects, d_used_bytes, d_used_objects, d_held_bytes, d_held_objects, created_at)
VALUES (@org_id, @id, @slice, @d_free_bytes, @d_free_objects, @d_used_bytes, @d_used_objects, @d_held_bytes, @d_held_objects, @now);

-- name: TakeChanges :many
-- The changes nobody has folded, a batch at a time; they are deleted by this statement, so the fold's transaction either keeps
-- them all folded or leaves them all for the next.
WITH taken AS MATERIALIZED (
    SELECT c.id FROM kernel.blob_quota_changes c WHERE c.org_id = @org_id ORDER BY c.created_at, c.id LIMIT @batch FOR UPDATE SKIP LOCKED
)
DELETE FROM kernel.blob_quota_changes d USING taken t WHERE d.org_id = @org_id AND d.id = t.id RETURNING slice, d_free_bytes, d_free_objects, d_used_bytes, d_used_objects, d_held_bytes, d_held_objects;

-- name: ApplyTotals :exec
UPDATE kernel.blob_quota_totals SET used_bytes = used_bytes + @d_used_bytes, used_objects = used_objects + @d_used_objects,
    held_bytes = held_bytes + @d_held_bytes, held_objects = held_objects + @d_held_objects
WHERE org_id = @org_id;

-- name: AddToSlice :execrows
-- Gives free room to one slice that no request holds at the moment (any slice will do: they are the same pool).
UPDATE kernel.blob_quota_slices u SET free_bytes = u.free_bytes + @d_free_bytes, free_objects = u.free_objects + @d_free_objects
WHERE u.org_id = @org_id AND u.id = (SELECT s.id FROM kernel.blob_quota_slices s WHERE s.org_id = @org_id ORDER BY s.slice FOR UPDATE SKIP LOCKED LIMIT 1);

-- name: DebitSlices :one
-- Takes room back from the slices (the limit went down), no more than they have; returns how much it took.
WITH locked AS (
    SELECT q.id, q.slice, q.free_bytes, q.free_objects FROM kernel.blob_quota_slices q WHERE q.org_id = @org_id FOR UPDATE SKIP LOCKED
), run AS (
    SELECT id, free_bytes, free_objects, coalesce(sum(free_bytes) OVER (ORDER BY slice ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0)::bigint AS prior,
           coalesce(sum(free_objects) OVER (ORDER BY slice ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0)::bigint AS prior_objects FROM locked
), take AS (
    SELECT id, least(free_bytes, greatest(sqlc.arg(bytes)::bigint - prior, 0))::bigint AS bytes,
           least(free_objects, greatest(sqlc.arg(objects)::bigint - prior_objects, 0))::bigint AS objects FROM run
), moved AS (
    UPDATE kernel.blob_quota_slices s SET free_bytes = s.free_bytes - t.bytes, free_objects = s.free_objects - t.objects
    FROM take t WHERE s.org_id = @org_id AND s.id = t.id
    RETURNING t.bytes, t.objects
)
SELECT coalesce(sum(m.bytes), 0)::bigint AS bytes, coalesce(sum(m.objects), 0)::bigint AS objects FROM moved m;

-- name: QuotaState :one
-- What is free in the slices and what the totals say (after the last fold).
SELECT coalesce((SELECT sum(s.free_bytes) FROM kernel.blob_quota_slices s WHERE s.org_id = @org_id), 0)::bigint AS free_bytes,
       coalesce((SELECT sum(s.free_objects) FROM kernel.blob_quota_slices s WHERE s.org_id = @org_id), 0)::bigint AS free_objects,
       coalesce((SELECT t.used_bytes FROM kernel.blob_quota_totals t WHERE t.org_id = @org_id), 0)::bigint AS used_bytes,
       coalesce((SELECT t.used_objects FROM kernel.blob_quota_totals t WHERE t.org_id = @org_id), 0)::bigint AS used_objects,
       coalesce((SELECT t.held_bytes FROM kernel.blob_quota_totals t WHERE t.org_id = @org_id), 0)::bigint AS held_bytes,
       coalesce((SELECT t.held_objects FROM kernel.blob_quota_totals t WHERE t.org_id = @org_id), 0)::bigint AS held_objects;

-- name: PendingChanges :one
-- The changes not yet folded, summed (at most a page of them: the fold keeps the pile short).
SELECT coalesce(sum(c.d_free_bytes), 0)::bigint AS free_bytes, coalesce(sum(c.d_free_objects), 0)::bigint AS free_objects,
       coalesce(sum(c.d_used_bytes), 0)::bigint AS used_bytes, coalesce(sum(c.d_used_objects), 0)::bigint AS used_objects,
       coalesce(sum(c.d_held_bytes), 0)::bigint AS held_bytes, coalesce(sum(c.d_held_objects), 0)::bigint AS held_objects,
       count(*)::bigint AS changes
FROM (SELECT p.d_free_bytes, p.d_free_objects, p.d_used_bytes, p.d_used_objects, p.d_held_bytes, p.d_held_objects
      FROM kernel.blob_quota_changes p WHERE p.org_id = @org_id ORDER BY p.created_at LIMIT 1000) c;

-- name: DeleteHoldsOfObject :execrows
DELETE FROM kernel.blob_holds WHERE org_id = @org_id AND object_id = @object_id;

-- name: MarkErasing :execrows
-- Notes that the erasure of the Organization has begun and when it is due; it changes a row the first time only, so the caller can tell.
-- The time is the database's own unless a test gives one, so every server judges the erasure by the same clock.
UPDATE kernel.blob_quota_totals SET erasing_at = coalesce(sqlc.narg('now')::timestamptz, now()),
    erase_due_at = coalesce(sqlc.narg('now')::timestamptz, now()) + interval '1 millisecond' * @deadline_ms::bigint
WHERE org_id = @org_id AND erasing_at IS NULL;

-- name: AnyActiveHold :one
-- Ordered by id so that the index of active holds (org_id, id) serves it however many holds the Organization has.
SELECT count(*)::bigint AS held FROM (SELECT h.id FROM kernel.blob_holds h WHERE h.org_id = @org_id AND h.released_at IS NULL ORDER BY h.id LIMIT 1) h;

-- name: NextSessions :many
-- The sessions of the Organization that have ended or are about to, oldest end first: what the sweep and the erasure work through.
SELECT id, state FROM kernel.blob_sessions WHERE org_id = @org_id AND expires_at <= @until ORDER BY expires_at, id LIMIT @batch;

-- name: NextObjects :many
SELECT id, state, store, store_key, size FROM kernel.blob_objects WHERE org_id = @org_id ORDER BY id LIMIT @batch;

-- name: EraseSession :execrows
DELETE FROM kernel.blob_sessions WHERE org_id = @org_id AND id = @id;

-- name: EraseObject :execrows
DELETE FROM kernel.blob_objects WHERE org_id = @org_id AND id = @id;

-- name: NextTombstones :many
-- Objects whose grace is over, oldest first: what the sweep works through when a removal job was lost or gave up.
SELECT id, state, size FROM kernel.blob_objects WHERE org_id = @org_id AND state <> 'live' AND remove_at <= @due ORDER BY remove_at, id LIMIT @batch;

-- name: ReserveOneSlice :many
-- Takes bytes and objects from one slice that has them and that no other request holds, starting the look at a slice of the
-- caller's choice so requests do not all reach for the same one. Nothing comes back when no single slice can give all of it.
WITH pick AS (
    SELECT q.id FROM kernel.blob_quota_slices q
    WHERE q.org_id = @org_id AND q.free_bytes >= sqlc.arg(bytes)::bigint AND q.free_objects >= sqlc.arg(objects)::bigint
    ORDER BY ((q.slice - sqlc.arg(start)::int4 + 16) % 16), q.slice
    LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE kernel.blob_quota_slices s
SET free_bytes = s.free_bytes - sqlc.arg(bytes)::bigint, free_objects = s.free_objects - sqlc.arg(objects)::bigint
FROM pick p WHERE s.org_id = @org_id AND s.id = p.id
RETURNING s.slice;

-- name: AddToSliceNumbered :execrows
-- The fold's second choice when every slice is held: it waits (bounded by the lock timeout of the connection) for one slice.
UPDATE kernel.blob_quota_slices SET free_bytes = free_bytes + @d_free_bytes, free_objects = free_objects + @d_free_objects
WHERE org_id = @org_id AND slice = @slice;

-- name: HasCacheDependents :one
SELECT EXISTS (SELECT 1 FROM kernel.blob_objects o WHERE o.org_id = @org_id AND o.source_object_id = sqlc.arg(object_id)::uuid AND o.state = 'live') AS has;

-- name: StoreHoldsOpenSessions :one
SELECT EXISTS (SELECT 1 FROM kernel.blob_sessions s WHERE s.org_id = @org_id AND s.kind_name = @kind_name AND s.store = @store AND s.state IN ('open', 'closing')) AS holds;

-- name: SetContentDigest :execrows
-- Records the checksum of the plaintext this part computed from the bytes it received, while the session is open and its checksum is in
-- the state the caller read (the caller compared a declared checksum with the computed one first).
UPDATE kernel.blob_sessions SET content_digest_sealed = @content_digest_sealed, content_check = 'verified'
WHERE org_id = @org_id AND id = @id AND store_key = @store_key AND state = 'open' AND content_check = @was;

-- name: SetSessionDigest :execrows
-- The digest of the content of an object made from the parts of a growing object, on its session while it is open: computed from the
-- parts (verified), or the one the writer declared when it is not that one (asserted, so the verifier quarantines the object).
UPDATE kernel.blob_sessions SET content_digest_sealed = @content_digest_sealed, content_check = @content_check
WHERE org_id = @org_id AND id = @id AND state = 'open';

-- name: NamedKeys :many
-- What names the keys made from these ids: the key an object or a session of the Organization holds, and '' for a segment of a
-- growing object, whose key is the plain one of its id.
SELECT o.id, o.store_key FROM kernel.blob_objects o WHERE o.org_id = @org_id AND o.id = ANY(sqlc.arg(ids)::uuid[])
UNION ALL
SELECT s.id, s.store_key FROM kernel.blob_sessions s WHERE s.org_id = @org_id AND s.id = ANY(sqlc.arg(ids)::uuid[])
UNION ALL
SELECT g.id, ''::text FROM kernel.blob_growing_parts g WHERE g.org_id = @org_id AND g.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ErasureDue :one
-- Whether the erasure fence has passed since the erasure of the Organization began, and whether its deadline has, judged in one
-- statement by one clock: the database's own unless a test gives one. No row when the Organization never had its quota made.
SELECT t.erase_due_at,
       coalesce(t.erasing_at + interval '1 millisecond' * @fence_ms::bigint <= coalesce(sqlc.narg('now')::timestamptz, now()), false)::bool AS fenced,
       coalesce(t.erase_due_at < coalesce(sqlc.narg('now')::timestamptz, now()), false)::bool AS overdue
FROM kernel.blob_quota_totals t WHERE t.org_id = @org_id;

-- name: IsSuspended :one
-- Whether a platform hold is active: the Organization may be read and not written. Ordered by id so the index of platform holds serves it.
SELECT count(*)::bigint AS suspended FROM (SELECT h.id FROM kernel.blob_holds h WHERE h.org_id = @org_id AND h.released_at IS NULL AND h.holder_kind = 'platform' ORDER BY h.id LIMIT 1) h;

-- name: NextAsserted :many
-- Objects whose plaintext checksum was asserted and not yet checked.
SELECT id, kind_name, size, plain_size, seal_mode, created_at FROM kernel.blob_objects WHERE org_id = @org_id AND state = 'live' AND content_check = 'asserted' AND seal_mode <> 'client' ORDER BY id LIMIT @batch;

-- name: VerifyObject :execrows
UPDATE kernel.blob_objects SET content_check = 'verified' WHERE org_id = @org_id AND id = @id AND state = 'live' AND content_check = 'asserted';

-- name: QuarantineObject :execrows
-- The bytes are not the content that was declared: the object is set apart, readable by no one and deleted by no job.
UPDATE kernel.blob_objects SET content_check = 'mismatch', quarantined_at = @now WHERE org_id = @org_id AND id = @id AND state = 'live' AND content_check = 'asserted';

-- name: FindByContent :one
-- An object of the same content in the same scope of the Organization, by the blind index of the checksum under every index key the
-- Organization has. The scope is always given: there is no lookup that spans scopes, and none across Organizations.
SELECT id FROM kernel.blob_objects WHERE org_id = @org_id AND content_scope = @content_scope::uuid AND content_digest_bidx = ANY(sqlc.arg(candidates)::bytea[])
  AND content_check = 'verified' AND state = 'live' ORDER BY id LIMIT 1;

-- name: NextExpired :many
-- Objects whose lifetime is over and that no hold keeps, the oldest first.
SELECT o.id, o.kind_name, o.size, o.plain_size, o.expires_at, o.created_at FROM kernel.blob_objects o WHERE o.org_id = @org_id AND o.state = 'live' AND o.expires_at IS NOT NULL AND o.expires_at <= @now AND o.quarantined_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM kernel.blob_holds h WHERE h.org_id = @org_id AND h.object_id = o.id AND h.released_at IS NULL)
ORDER BY o.expires_at, o.id LIMIT @batch;

-- name: TouchObjects :execrows
-- Records the use of objects of a kind whose lifetime counts from its last use, and moves their end. Rows another request holds are skipped.
WITH picked AS (
    SELECT o.id FROM kernel.blob_objects o WHERE o.org_id = @org_id AND o.id = ANY(sqlc.arg(ids)::uuid[]) AND o.kind_name = @kind_name AND o.state = 'live'
      AND (o.last_used_at IS NULL OR o.last_used_at < @used_at::timestamptz) FOR UPDATE SKIP LOCKED
)
UPDATE kernel.blob_objects u SET last_used_at = @used_at::timestamptz, expires_at = @expires_at::timestamptz
FROM picked WHERE u.org_id = @org_id AND u.id = picked.id;

-- name: RestoreObject :execrows
-- Takes a deleted object back while its undo window is open.
UPDATE kernel.blob_objects SET state = 'live', tombstoned_at = NULL, remove_at = NULL WHERE org_id = @org_id AND id = @id AND state = 'tombstoned' AND remove_at > @now;

-- name: SetExpiry :execrows
-- Moves the end of the lifetime of a live object (a retention or a dependent that keeps it a while longer).
UPDATE kernel.blob_objects SET expires_at = @expires_at WHERE org_id = @org_id AND id = @id AND state = 'live';

-- name: TouchTotalsForSync :execrows
-- The first statement of the sync of the limits: it writes the Organization's totals row, so two syncs cannot both go on from the same
-- snapshot (the second waits for the first and then fails to serialise, and is run again from the new state).
UPDATE kernel.blob_quota_totals SET limits_synced_at = @now::timestamptz WHERE org_id = @org_id;

-- Growing objects (growing.go). An append is one statement (AppendSegment); the others run when a growing object starts, when its
-- lease is taken, when it is committed and made an ordinary object, and when it is removed.

-- name: InsertGrowing :exec
INSERT INTO kernel.blob_growing (org_id, id, kind_name, state, store, seal_mode, key_version, placement_generation, holder_name, holder_id,
    lease_token, lease_expires_at, reserved_bytes, slices, slice_bytes, slice_objects, created_at, written_at)
VALUES (@org_id, @id, @kind_name, 'growing', @store, @seal_mode, sqlc.narg('key_version'), @placement_generation, @holder_name, @holder_id,
    1, @lease_until, @reserved_bytes, @slices, @slice_bytes, @slice_objects, @now, @now);

-- name: GetGrowing :one
SELECT * FROM kernel.blob_growing WHERE org_id = @org_id AND id = @id;

-- name: AppendSegment :execrows
-- The append: the segment is inserted and its object advanced in one statement, only by the holder of the lease, only where the object
-- ends, only within the room the object reserved and the limits it was given, only while the placement is the one the writer was told
-- of, and never while a platform hold stands. A statement that changes nothing tells the caller to read the row and say why.
WITH g AS (
    UPDATE kernel.blob_growing o
    SET plain_size = o.plain_size + sqlc.arg(plain_bytes)::bigint, size = o.size + sqlc.arg(stored_bytes)::bigint, segments = o.segments + 1,
        written_at = @now, lease_expires_at = @lease_until, digest_state_sealed = sqlc.narg('digest_state_sealed')
    WHERE o.org_id = @org_id AND o.id = @object_id AND o.state = 'growing' AND o.lease_token = @token AND o.plain_size = sqlc.arg(plain_offset)::bigint
      AND o.size + sqlc.arg(stored_bytes)::bigint <= o.reserved_bytes AND o.segments < sqlc.arg(max_segments)::int4
      AND o.plain_size + sqlc.arg(plain_bytes)::bigint <= sqlc.arg(max_size)::bigint
      AND EXISTS (SELECT 1 FROM kernel.blob_placements p WHERE p.org_id = o.org_id AND p.kind_name = o.kind_name AND p.generation = o.placement_generation)
      AND NOT EXISTS (SELECT 1 FROM kernel.blob_holds h WHERE h.org_id = o.org_id AND h.released_at IS NULL AND h.holder_kind = 'platform')
    RETURNING o.org_id, o.id
)
INSERT INTO kernel.blob_growing_parts (org_id, id, object_id, plain_offset, plain_size, size, checksum, content_digest_sealed, created_at)
SELECT g.org_id, @id, g.id, sqlc.arg(plain_offset)::bigint, sqlc.arg(plain_bytes)::bigint, sqlc.arg(stored_bytes)::bigint, @checksum, sqlc.narg('content_digest_sealed'), @now FROM g;

-- name: LockOpenUploads :exec
-- Held to the end of the transaction that makes an upload: two uploads of an Organization made at once are counted one after the
-- other, so the cap on open uploads cannot be passed between a count and the row it allows.
SELECT pg_advisory_xact_lock(hashtextextended('launchway.open-uploads:' || (@org_id::uuid)::text, 0));

-- name: CountOpenGrowing :one
-- How many growing objects of a holder's kind of record the Organization has open: the count an Organization's cap on open uploads is
-- held to.
SELECT count(*) FROM kernel.blob_growing WHERE org_id = @org_id AND state = 'growing' AND holder_name = @holder_name;

-- name: RenewLease :many
-- An append of nothing: the holder of the lease says it is still there, and learns how much is durable.
UPDATE kernel.blob_growing SET lease_expires_at = @lease_until
WHERE org_id = @org_id AND id = @id AND state = 'growing' AND lease_token = @token
RETURNING plain_size;

-- name: SetGrowingGeneration :execrows
-- After the placement changed and still allows the store of the object: the appends are told the generation it is now.
UPDATE kernel.blob_growing SET placement_generation = @generation
WHERE org_id = @org_id AND id = @id AND state = 'growing' AND placement_generation = @was;

-- name: ExtendReservation :execrows
-- Adds a step of reserved room to the object, for the holder of the lease only.
UPDATE kernel.blob_growing
SET reserved_bytes = reserved_bytes + sqlc.arg(bytes)::bigint, slices = slices || sqlc.arg(slices)::int2[],
    slice_bytes = slice_bytes || sqlc.arg(slice_bytes)::bigint[], slice_objects = slice_objects || sqlc.arg(slice_objects)::bigint[]
WHERE org_id = @org_id AND id = @id AND state = 'growing' AND lease_token = @token;

-- name: TakeLease :one
-- A new writer takes the lease once the last one's has run out: the token grows by one, so the last writer can never append again.
-- Of two that take it at once, the second finds the lease running and takes nothing.
UPDATE kernel.blob_growing SET lease_token = lease_token + 1, lease_expires_at = @lease_until
WHERE org_id = @org_id AND id = @id AND state = 'growing' AND lease_expires_at <= @now
RETURNING lease_token, lease_expires_at, plain_size;

-- name: CommitGrowing :execrows
-- The holder of the lease fixes the final size (what is durable) and the digest it declares; nothing is appended after.
UPDATE kernel.blob_growing SET state = 'committed', committed_at = @now, content_digest_sealed = sqlc.narg('content_digest_sealed'), content_check = @content_check
WHERE org_id = @org_id AND id = @id AND state = 'growing' AND lease_token = @token AND plain_size = @plain_size;

-- name: EndGrowing :execrows
-- Ends the growth of an object whose writer is gone at what is durable, for the record that holds it. The writer's lease is taken from it, so that
-- its own commit, which may come late, is refused like its appends.
UPDATE kernel.blob_growing SET state = 'committed', committed_at = @now, lease_token = lease_token + 1
WHERE org_id = @org_id AND id = @id AND state = 'growing' AND holder_name = @holder_name AND holder_id = @holder_id;

-- name: MarkComposed :execrows
-- In the transaction that commits the ordinary object: the growing object is composed, and its segments wait out the grace.
UPDATE kernel.blob_growing SET state = 'composed', composed_at = @now WHERE org_id = @org_id AND id = @id AND state = 'committed';

-- name: AbandonGrowing :execrows
-- Claims a growing object for removal: the writer gives up (with its token), or nobody wrote for longer than the idle limit. A lease
-- kept alive by renewals alone does not keep an object that takes no parts.
UPDATE kernel.blob_growing SET state = 'abandoned'
WHERE org_id = @org_id AND id = @id AND state = 'growing'
  AND (lease_token = sqlc.narg('token')::bigint OR written_at <= @idle_before);

-- name: GetSegmentAt :one
SELECT id, plain_offset, plain_size, size, checksum, content_digest_sealed FROM kernel.blob_growing_parts
WHERE org_id = @org_id AND object_id = @object_id AND plain_offset = @plain_offset;

-- name: SegmentsFrom :many
-- The segments that hold the content from a place on, in order: the one the place falls in (the last that starts at or before it),
-- then the ones after it. Each half is one range of the index of the object's segments: neither reads a segment of another object or
-- one before the place.
SELECT s.id, s.plain_offset, s.plain_size, s.size, s.checksum FROM (
    (SELECT b.id, b.plain_offset, b.plain_size, b.size, b.checksum FROM kernel.blob_growing_parts b
     WHERE b.org_id = @org_id AND b.object_id = @object_id AND b.plain_offset <= sqlc.arg(from_offset)::bigint
     ORDER BY b.plain_offset DESC LIMIT 1)
    UNION ALL
    (SELECT a.id, a.plain_offset, a.plain_size, a.size, a.checksum FROM kernel.blob_growing_parts a
     WHERE a.org_id = @org_id AND a.object_id = @object_id AND a.plain_offset > sqlc.arg(from_offset)::bigint
       AND a.plain_offset < sqlc.arg(until_offset)::bigint
     ORDER BY a.plain_offset LIMIT @batch)
) s
WHERE s.plain_offset < sqlc.arg(until_offset)::bigint
ORDER BY s.plain_offset LIMIT @batch;

-- name: DeleteSegments :execrows
-- By the segments' own ids (the key of the table): the ids were read from the object's segments.
DELETE FROM kernel.blob_growing_parts WHERE org_id = @org_id AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteGrowing :execrows
DELETE FROM kernel.blob_growing WHERE org_id = @org_id AND id = @id AND state IN ('composed', 'abandoned');

-- name: EraseGrowing :execrows
DELETE FROM kernel.blob_growing WHERE org_id = @org_id AND id = @id;

-- name: NextIdleGrowing :many
SELECT id FROM kernel.blob_growing WHERE org_id = @org_id AND state = 'growing' AND written_at <= @idle_before ORDER BY written_at, id LIMIT @batch;

-- name: NextCommittedGrowing :many
SELECT id FROM kernel.blob_growing WHERE org_id = @org_id AND state = 'committed' AND committed_at <= @before ORDER BY committed_at, id LIMIT @batch;

-- name: NextEndedGrowing :many
-- The growing objects whose segments may go: abandoned ones, and composed ones past the grace.
SELECT id FROM kernel.blob_growing WHERE org_id = @org_id AND state IN ('composed', 'abandoned') AND (state = 'abandoned' OR composed_at <= @before)
ORDER BY composed_at, id LIMIT @batch;

-- name: DeferGrowing :execrows
-- A committed growing object whose making failed goes behind the others.
UPDATE kernel.blob_growing SET committed_at = @now WHERE org_id = @org_id AND id = @id AND state = 'committed';

-- name: QuarantineGrowing :execrows
-- A committed growing object that cannot be made an object is set apart: it is kept, and no job removes its parts.
UPDATE kernel.blob_growing SET state = 'quarantined', quarantined_at = @now WHERE org_id = @org_id AND id = @id AND state = 'committed';

-- name: NextQuarantinedGrowing :many
-- The quarantined growing objects, oldest first: what each sweep names until an operator acts.
SELECT id, quarantined_at FROM kernel.blob_growing WHERE org_id = @org_id AND state = 'quarantined' ORDER BY quarantined_at, id LIMIT @batch;

-- name: NextGrowing :many
-- Every growing object, whatever its state: what the erasure of the Organization works through.
SELECT id FROM kernel.blob_growing WHERE org_id = @org_id ORDER BY id LIMIT @batch;

-- name: NeighbourKeys :many
-- The keys of a few other objects of the Organization of a kind at a store: what it should hold, asked when it says it lacks another.
SELECT store_key FROM kernel.blob_objects WHERE org_id = @org_id AND kind_name = @kind_name AND store = @store AND state = 'live' AND id <> @id LIMIT @batch;

-- name: NextQuarantinedObjects :many
SELECT id FROM kernel.blob_objects WHERE org_id = @org_id AND state = 'live' AND content_check = 'mismatch' ORDER BY id LIMIT @batch;

-- name: ReleaseObject :execrows
-- A quarantined object that was read again and is what was declared.
UPDATE kernel.blob_objects SET content_check = 'verified', quarantined_at = NULL WHERE org_id = @org_id AND id = @id AND state = 'live' AND content_check = 'mismatch';

-- name: ReleaseGrowing :execrows
-- A quarantined growing object whose parts read right again waits to be made an object, as when it was committed.
UPDATE kernel.blob_growing SET state = 'committed', quarantined_at = NULL WHERE org_id = @org_id AND id = @id AND state = 'quarantined';
