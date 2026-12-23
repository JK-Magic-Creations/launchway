-- name: GetProject :one
-- A Project of the Organization, by id.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND id = @id;

-- name: LockProject :one
-- A Project of the Organization, locked for the rest of the transaction, so changes to one Project are made one after the other.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: GetProjectByPath :one
-- A Project of the Organization, by its path.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND path = @path;

-- name: InsertProject :exec
-- A new Project below another, or at the top.
INSERT INTO kernel.projects (org_id, id, parent_id, name, path, ancestors, depth, is_default, created_at, updated_at)
VALUES (@org_id, @id, sqlc.narg(parent_id), @name, @path, @ancestors::uuid[], @depth, @is_default, @now::timestamptz, @now::timestamptz);

-- name: InsertDefaultProject :execrows
-- The default Project, unless it exists: two writes that need it at once make it once.
INSERT INTO kernel.projects (org_id, id, parent_id, name, path, ancestors, depth, is_default, created_at, updated_at)
VALUES (@org_id, @id, NULL, @name, @path, @ancestors::uuid[], 1, true, @now::timestamptz, @now::timestamptz)
ON CONFLICT DO NOTHING;

-- name: ListProjectsSinceAfterID :many
-- The Projects of the Organization made or changed at or after a time, after an id, in the order of their ids: at most row_limit. The
-- second look of the catch-up reads the Projects made or changed since it began, which an id order alone did not show it. Every
-- change of a Project sets updated_at.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND updated_at >= @since::timestamptz AND id > @after ORDER BY id LIMIT @row_limit;

-- name: ListProjectsAfterID :many
-- The Projects of the Organization after an id, in the order of their ids: at most row_limit. A Project that is renamed or moved
-- keeps its id, so a walk by id sees each Project once whatever happens to its path.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @row_limit;

-- name: ListTopProjects :many
-- The Projects at the top of the Organization after a path, in the order of their paths: at most row_limit.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND parent_id IS NULL AND path > @after ORDER BY path LIMIT @row_limit;

-- name: ListChildProjects :many
-- The children of a Project after a path, in the order of their paths: at most row_limit.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND parent_id = @parent_id AND path > @after ORDER BY path LIMIT @row_limit;

-- name: ListProjectRange :many
-- The Projects whose paths are in [from_path, to_path) and after a path, in the order of their paths: a prefix search, or
-- everything below a Project. At most row_limit.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects WHERE org_id = @org_id AND path >= @from_path AND path < @to_path AND path > @after ORDER BY path LIMIT @row_limit;

-- name: ListProjectsFiltered :many
-- The Projects of the Organization after a path, in the order of their paths, at most row_limit: those whose paths are in
-- [from_path, to_path) (a prefix search, one range of the index) and in a state (state; empty for both).
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects
WHERE org_id = @org_id AND path > @after AND path >= @from_path AND path < @to_path
  AND (@state::text = '' OR state = @state::text)
ORDER BY path LIMIT @row_limit;

-- name: ListProjectsAmong :many
-- The Projects among the ids given, after a path, in the order of their paths, at most row_limit, in a state (state; empty for
-- both): each id is read by the primary key, so the cost follows the ids and not the Organization.
SELECT id, parent_id, name, path, ancestors, depth, is_default, state, version, created_at, updated_at, archived_at
FROM kernel.projects
WHERE org_id = @org_id AND id = ANY (@ids::uuid[]) AND path > @after
  AND (@state::text = '' OR state = @state::text)
ORDER BY path LIMIT @row_limit;

-- name: CountProjects :one
-- How many Projects the Organization has, counted up to a bound: the limit is checked by reading at most bound entries of the
-- primary key, in its order, so the count is read from the index even where one Organization holds most of the table.
SELECT count(*) FROM (SELECT 1 FROM kernel.projects WHERE org_id = @org_id ORDER BY org_id, id LIMIT @bound) AS counted;

-- name: SubtreeSize :one
-- How many Projects are in [from_path, to_path), the Projects below one, counted up to a bound, the deepest of them and the
-- longest of their paths.
SELECT count(*)::int8 AS projects, coalesce(max(depth), 0)::int2 AS deepest, coalesce(max(octet_length(path)), 0)::int4 AS longest
FROM (SELECT depth, path FROM kernel.projects WHERE org_id = @org_id AND path >= @from_path AND path < @to_path LIMIT @bound) AS below;

-- name: SubtreeIDs :many
-- The Projects in [from_path, to_path), deepest first, at most row_limit: what a recursive deletion removes and a move rewrites.
SELECT id, path, is_default, name, state FROM kernel.projects
WHERE org_id = @org_id AND path >= @from_path AND path < @to_path ORDER BY depth DESC, path LIMIT @row_limit;

-- name: AnyResourceIn :one
-- Whether any of the Projects named holds a resource.
SELECT EXISTS (SELECT 1 FROM kernel.resources WHERE org_id = @org_id AND project_id = ANY (@project_ids::uuid[]));

-- name: AnyChildOf :one
-- Whether a Project has a child.
SELECT EXISTS (SELECT 1 FROM kernel.projects WHERE org_id = @org_id AND parent_id = @parent_id);

-- name: UpdateProjectPlace :execrows
-- Gives one Project a new parent, name, path, ancestors and depth, and a new version; only from the version read.
UPDATE kernel.projects SET parent_id = sqlc.narg(parent_id), name = @name, path = @path, ancestors = @ancestors::uuid[], depth = @depth,
    version = version + 1, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND version = @version;

-- name: MoveDescendants :execrows
-- Rewrites the Projects below a moved one, each found by its primary key: its new path (the caller swaps the old prefix for the
-- new one), and its ancestors, the ones above the moved Project replaced by the new ones. Run after the moved Project itself, in
-- the same transaction.
UPDATE kernel.projects AS p SET path = n.path, ancestors = @new_ancestors::uuid[] || p.ancestors[@first_kept::int4 : 64],
    depth = p.depth + @depth_change::int2, version = p.version + 1, updated_at = @now::timestamptz
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@paths::bytea[]) AS path) AS n
WHERE p.org_id = @org_id AND p.id = n.id;

-- name: SetProjectState :execrows
-- Archives or restores one Project, from the version read.
UPDATE kernel.projects SET state = @state, archived_at = sqlc.narg(archived_at), version = version + 1, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND version = @version;

-- name: ArchivedIn :many
-- The Projects among those named that are archived: a Project is frozen when it or one of its ancestors is.
SELECT id FROM kernel.projects WHERE org_id = @org_id AND id = ANY (@ids::uuid[]) AND state = 'archived';

-- name: DeleteProject :execrows
-- Removes one Project; its aliases go with it.
DELETE FROM kernel.projects WHERE org_id = @org_id AND id = @id;

-- name: InsertAlias :exec
-- An old path of a Project.
INSERT INTO kernel.project_aliases (org_id, id, path, project_id, created_at) VALUES (@org_id, @id, @path, @project_id, @now::timestamptz)
ON CONFLICT (org_id, path) DO UPDATE SET project_id = excluded.project_id, created_at = excluded.created_at;

-- name: DeleteAlias :execrows
-- Removes the alias of a path, which a Project now takes.
DELETE FROM kernel.project_aliases WHERE org_id = @org_id AND path = @path;

-- name: DeleteAliasesIn :execrows
-- Removes the aliases of the paths in [from_path, to_path): a Project that takes a path takes everything below it.
DELETE FROM kernel.project_aliases WHERE org_id = @org_id AND path >= @from_path AND path < @to_path;

-- name: FindAliases :many
-- The aliases among the paths given: the prefixes of a path that is not a Project's, longest first.
SELECT path, project_id FROM kernel.project_aliases WHERE org_id = @org_id AND path = ANY (@paths::bytea[]) ORDER BY octet_length(path) DESC;

-- name: CountAliases :one
-- How many aliases the Organization has, counted up to a bound, from the primary key in its order (as CountProjects).
SELECT count(*) FROM (SELECT 1 FROM kernel.project_aliases WHERE org_id = @org_id ORDER BY org_id, id LIMIT @bound) AS counted;

-- name: DropOldestAliases :many
-- Removes the oldest aliases of the Organization, at most row_limit, and returns their paths: the ids are read from the index of
-- their age and each row is then found by its primary key.
DELETE FROM kernel.project_aliases AS a WHERE a.org_id = @org_id AND a.id = ANY (ARRAY(
    SELECT o.id FROM kernel.project_aliases AS o WHERE o.org_id = @org_id ORDER BY o.created_at, o.id LIMIT @row_limit))
RETURNING a.path;

-- name: GetSettings :one
-- The Organization's own settings of its Projects.
SELECT id, max_depth, allow_public, version, updated_at FROM kernel.project_settings WHERE org_id = @org_id;

-- name: UpsertSettings :execrows
-- Sets the Organization's settings of its Projects, from the version read (0 when there was no row).
INSERT INTO kernel.project_settings (org_id, id, max_depth, allow_public, version, updated_at)
VALUES (@org_id, @id, @max_depth, @allow_public, 1, @now::timestamptz)
ON CONFLICT (org_id) DO UPDATE SET max_depth = excluded.max_depth, allow_public = excluded.allow_public, version = kernel.project_settings.version + 1, updated_at = excluded.updated_at
WHERE kernel.project_settings.version = @version;

-- name: GetResource :one
-- A resource of the Organization, by the module's id.
SELECT id, kind_name, project_id, visibility, created_at, updated_at FROM kernel.resources WHERE org_id = @org_id AND id = @id;

-- name: LockResource :one
-- A resource of the Organization, by the module's id, locked for the rest of the transaction: a move and a removal of one resource are
-- made one after the other, and each reads the Project the last one left it in.
SELECT id, kind_name, project_id, visibility, created_at, updated_at FROM kernel.resources WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: InsertResource :exec
-- A resource of a module, placed in a Project.
INSERT INTO kernel.resources (org_id, id, kind_name, project_id, visibility, created_at, updated_at)
VALUES (@org_id, @id, @kind_name, @project_id, @visibility, @now::timestamptz, @now::timestamptz);

-- name: MoveResource :execrows
-- Moves a resource of a kind from the Project it was read in to another: none moved means it is no longer there.
UPDATE kernel.resources SET project_id = @project_id, updated_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND kind_name = @kind_name AND project_id = @from_project_id;

-- name: SetResourceVisibility :execrows
-- Sets who may read a resource beyond its grants.
UPDATE kernel.resources SET visibility = @visibility, updated_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND kind_name = @kind_name;

-- name: DeleteResource :execrows
-- Removes a resource of a kind from the register: its module removed it.
DELETE FROM kernel.resources WHERE org_id = @org_id AND id = @id AND kind_name = @kind_name;

-- name: ListResources :many
-- The resources of a kind in a Project after an id, in the order of their ids: at most row_limit.
SELECT id, kind_name, project_id, visibility, created_at, updated_at FROM kernel.resources
WHERE org_id = @org_id AND project_id = @project_id AND kind_name = @kind_name AND id > @after AND hidden_at IS NULL ORDER BY id LIMIT @row_limit;

-- name: ListVisibleResources :many
-- ListResources for a caller who may not see the private ones. The condition is written out, so the statement can read the index of
-- the resources that are not private (resources_org_id_project_id_id_idx) and none of the others.
SELECT id, kind_name, project_id, visibility, created_at, updated_at FROM kernel.resources
WHERE org_id = @org_id AND project_id = @project_id AND kind_name = @kind_name AND id > @after AND hidden_at IS NULL AND visibility <> 'private' ORDER BY id LIMIT @row_limit;

-- name: GetFollows :one
-- What a resource follows, and whether it goes where that one is moved.
SELECT follows_id, (follow_stopped_at IS NULL)::bool AS is_following FROM kernel.resources WHERE org_id = @org_id AND id = @id;

-- name: SetFollows :exec
-- Sets what a resource follows, and whether it goes where that one is moved.
UPDATE kernel.resources SET follows_id = sqlc.narg(follows_id), follow_stopped_at = CASE WHEN @is_following::bool THEN NULL ELSE @now::timestamptz END
WHERE org_id = @org_id AND id = @id;

-- name: LeaderProject :one
-- The Project of the resource another follows, locked against a move for the rest of the transaction.
SELECT project_id FROM kernel.resources WHERE org_id = @org_id AND id = @id FOR SHARE;

-- name: LockFollowers :many
-- The resources that go where one resource is moved, locked, in the order of their ids: at most row_limit.
SELECT id, kind_name, project_id, visibility, created_at, updated_at FROM kernel.resources
WHERE org_id = @org_id AND follows_id = @follows_id AND follow_stopped_at IS NULL ORDER BY id LIMIT @row_limit FOR UPDATE;

-- name: Unfollow :exec
-- Lets go of every resource that followed one that is removed: each stays where it is.
UPDATE kernel.resources SET follows_id = NULL, follow_stopped_at = NULL WHERE org_id = @org_id AND follows_id = @follows_id;

-- name: PlacedResources :many
-- What the register holds of the ids named: who may read each, and whether it is left out of lists. An id with no place has no row.
SELECT id, visibility, (hidden_at IS NOT NULL)::bool AS is_hidden FROM kernel.resources WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: ResourcesAfter :many
-- The resources of every kind after an id, in the order of their ids: at most row_limit.
SELECT id, kind_name FROM kernel.resources WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @row_limit;

-- name: CarryResource :exec
-- Who may read a resource and whether it is left out of lists, as its module holds them.
UPDATE kernel.resources SET visibility = @visibility, hidden_at = CASE WHEN @is_hidden::bool THEN @now::timestamptz END, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND kind_name = @kind_name;

-- name: ListProjectResources :many
-- The resources of every kind in a Project after a kind and an id, in the order of kind and id: at most row_limit. The index leads with
-- the Organization, the Project, the kind and the id, so the walk is one range of it. A private resource is left out before the
-- page is taken unless with_private says the caller may see them, so the size of a page says nothing of the ones left out.
SELECT id, kind_name, project_id, visibility, created_at, updated_at FROM kernel.resources
WHERE org_id = @org_id AND project_id = @project_id AND (kind_name, id) > (@after_kind::text, @after_id::uuid) AND hidden_at IS NULL AND (@with_private::bool OR visibility <> 'private') ORDER BY kind_name, id LIMIT @row_limit;

-- name: LockAncestors :many
-- The Projects named (a Project and those above it), each locked against a change for the rest of the transaction, with their
-- states: a resource placed in a Project is placed in one that is not archived and not deleted while the placement commits.
SELECT id, state FROM kernel.projects WHERE org_id = @org_id AND id = ANY (@ids::uuid[]) ORDER BY depth FOR SHARE;

-- name: ListHookMarks :many
-- How far each module's hooks have been told of the Organization's existing Projects: at most one row for each module.
SELECT module, after_id, is_done, (settled_at IS NOT NULL)::boolean AS is_settled, began_at, updated_at FROM kernel.project_hook_marks WHERE org_id = @org_id ORDER BY module LIMIT @row_limit;

-- name: ReopenHookMark :exec
-- Makes a settled mark look again: at the Projects made or changed since a margin before it was settled (began_at moves there), or,
-- when is_done is false, from the start.
UPDATE kernel.project_hook_marks SET after_id = @after_id, is_done = @is_done, settled_at = NULL,
    began_at = updated_at - make_interval(secs => @margin_seconds::float8), updated_at = @now::timestamptz
WHERE org_id = @org_id AND module = @module AND settled_at IS NOT NULL;

-- name: AnyProjectChangedSince :one
-- Whether a Project was made or changed since a time.
SELECT EXISTS (SELECT 1 FROM kernel.projects WHERE org_id = @org_id AND updated_at >= @since::timestamptz);

-- name: ExistingProjects :many
-- Which of the ids given are Projects of the Organization.
SELECT id FROM kernel.projects WHERE org_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: UpsertHookMark :exec
-- Moves a module's mark: the last Project it was told of, whether it has been told of them all, and whether the second look is done.
-- began_at is set by the first write and never moved.
INSERT INTO kernel.project_hook_marks (org_id, id, module, after_id, is_done, settled_at, began_at, updated_at)
VALUES (@org_id, @id, @module, @after_id, @is_done, CASE WHEN @is_settled::boolean THEN @now::timestamptz END, @now::timestamptz, @now::timestamptz)
ON CONFLICT (org_id, module) DO UPDATE SET after_id = excluded.after_id, is_done = excluded.is_done, settled_at = excluded.settled_at, updated_at = excluded.updated_at;

-- name: LockSweep :one
-- How far a look at every Organization has come, locked until the transaction ends.
SELECT build, after_id, is_done, has_failed, began_at, seen_at FROM kernel.graph_sweeps WHERE name = @name FOR UPDATE;

-- name: SaveSweep :exec
INSERT INTO kernel.graph_sweeps (id, name, build, after_id, is_done, has_failed, began_at, seen_at)
VALUES (@id, @name, @build, @after_id, @is_done, @has_failed, @began_at, @seen_at)
ON CONFLICT (name) DO UPDATE SET build = excluded.build, after_id = excluded.after_id, is_done = excluded.is_done,
    has_failed = excluded.has_failed, began_at = excluded.began_at, seen_at = excluded.seen_at;

-- name: ListWaitingSweeps :many
-- The records with the prefix after a name, in the order of their names: the Organizations a look is still owed, at most
-- row_limit. The prefix is asked for as a prefix, never as a range of names: where the database's collation passes punctuation
-- by, such a range holds nothing.
SELECT name, after_id FROM kernel.graph_sweeps WHERE starts_with(name, @prefix::text) AND name > @from_name ORDER BY name LIMIT @row_limit;

-- name: DeleteSweep :exec
DELETE FROM kernel.graph_sweeps WHERE name = @name;

-- name: InsertReport :exec
-- One report of a run, not yet added into the sums. No report waits for another.
INSERT INTO kernel.resource_reports (org_id, id, resource_id, run_id, run_number, status, is_on_default, is_tolerated, reported_at)
VALUES (@org_id, @id, @resource_id, @run_id, @run_number, @status, @on_default, @tolerated, @at::timestamptz);

-- name: TryLockWork :many
-- Takes the lock under which a resource's reports are added into its sums, for the rest of the transaction, if nobody holds it: the
-- lock is on the resource's row, so a move or a removal in flight leaves the reports for the next holder.
SELECT id FROM kernel.resources WHERE org_id = @org_id AND id = @id FOR NO KEY UPDATE SKIP LOCKED;

-- name: LockWork :one
-- Waits for the lock of TryLockWork: for a recount, which no run's report waits for.
SELECT id FROM kernel.resources WHERE org_id = @org_id AND id = @id FOR NO KEY UPDATE;

-- name: ReportsOf :many
-- The reports of a resource not yet added, oldest first: at most row_limit.
SELECT id, run_id, run_number, status, is_on_default AS on_default, is_tolerated AS tolerated, reported_at AS at FROM kernel.resource_reports
WHERE org_id = @org_id AND resource_id = @resource_id ORDER BY id LIMIT @row_limit;

-- name: DeleteReports :exec
DELETE FROM kernel.resource_reports WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: DeleteReportsOfRuns :exec
-- The reports that a recount's reading of the runs already says: every report of a run it saw ended, the start of one it saw going
-- on (whose end may have been reported since), and every report made before the time given.
DELETE FROM kernel.resource_reports WHERE org_id = @org_id AND resource_id = @resource_id
    AND (run_id = ANY(@ended_ids::uuid[]) OR (status = '' AND run_id = ANY(@going_ids::uuid[])) OR reported_at < @before::timestamptz);

-- name: GetWork :many
SELECT id, last_run_id, last_run_number, last_run_status, last_run_at, decided_number, is_failing, has_tolerated FROM kernel.resource_work
WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: UpsertWork :exec
INSERT INTO kernel.resource_work (org_id, id, last_run_id, last_run_number, last_run_status, last_run_at, decided_number, is_failing, has_tolerated)
VALUES (@org_id, @id, @last_run_id, @last_run_number, @last_run_status, @last_run_at::timestamptz, @decided_number, @is_failing, @has_tolerated)
ON CONFLICT (org_id, id) DO UPDATE SET last_run_id = excluded.last_run_id, last_run_number = excluded.last_run_number, last_run_status = excluded.last_run_status,
    last_run_at = excluded.last_run_at, decided_number = excluded.decided_number, is_failing = excluded.is_failing, has_tolerated = excluded.has_tolerated;

-- name: AddDay :exec
-- Adds the runs that ended on a day to what is held of it.
INSERT INTO kernel.resource_days (org_id, id, resource_id, day, runs, failed)
VALUES (@org_id, @id, @resource_id, @day, @runs, @failed)
ON CONFLICT (org_id, resource_id, day) DO UPDATE SET runs = kernel.resource_days.runs + excluded.runs, failed = kernel.resource_days.failed + excluded.failed;

-- name: DeleteDays :exec
-- Removes what a resource ran before a day (the days no longer kept), or from it on (a recount writes them again).
DELETE FROM kernel.resource_days WHERE org_id = @org_id AND resource_id = @resource_id AND (day >= @from_day::int4) = @is_from::boolean;

-- name: WorkRows :many
-- All that says what the runs of the resources named add up to, in one statement, so that reports added meanwhile are counted once:
-- the sums (part 1), the days from since on (part 2) and the reports not yet added (part 3), oldest first, at most row_limit.
SELECT 1::int4 AS part, w.id AS resource_id, w.id AS row_id, w.last_run_id AS run_id, w.last_run_number AS run_number, w.last_run_status AS status,
    false AS on_default, w.has_tolerated AS tolerated, w.is_failing AS failing, w.last_run_at AS at, w.decided_number AS decided,
    0::int4 AS day, 0::int8 AS runs, 0::int8 AS failed
FROM kernel.resource_work w WHERE w.org_id = @org_id AND w.id = ANY(@ids::uuid[])
UNION ALL
SELECT 2, d.resource_id, d.id, d.id, 0, '', false, false, false, now(), 0, d.day, d.runs, d.failed
FROM kernel.resource_days d WHERE d.org_id = @org_id AND d.resource_id = ANY(@ids::uuid[]) AND d.day >= @since
UNION ALL
(SELECT 3, r.resource_id, r.id, r.run_id, r.run_number, r.status, r.is_on_default, r.is_tolerated, false, r.reported_at, 0, 0, 0, 0
FROM kernel.resource_reports r WHERE r.org_id = @org_id AND r.resource_id = ANY(@ids::uuid[])
    AND EXISTS (SELECT 1 FROM kernel.resources p WHERE p.org_id = @org_id AND p.id = r.resource_id) ORDER BY r.id LIMIT @row_limit)
ORDER BY 1, 3;

-- name: ForgetWork :exec
-- Removes the sums of a resource that was removed, its days and the reports not yet added.
WITH sums AS (DELETE FROM kernel.resource_work w WHERE w.org_id = @org_id AND w.id = @id),
    reports AS (DELETE FROM kernel.resource_reports r WHERE r.org_id = @org_id AND r.resource_id = @id)
DELETE FROM kernel.resource_days d WHERE d.org_id = @org_id AND d.resource_id = @id;
