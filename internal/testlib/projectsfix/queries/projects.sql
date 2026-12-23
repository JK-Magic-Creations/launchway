-- name: SeedTopProjects :exec
-- Writes count Projects at the top of one Organization in one statement, named t<n> (n from 0), each with the n-th id of a series:
-- a prefix the caller draws (the first 24 characters of a UUID's text) and n in twelve hexadecimal digits.
INSERT INTO kernel.projects (org_id, id, parent_id, name, path, ancestors, depth, created_at, updated_at)
SELECT p.org_id, (p.id_prefix || lpad(to_hex(g.n), 12, '0'))::uuid, NULL, 't' || g.n, ('t' || g.n)::bytea,
       ARRAY[(p.id_prefix || lpad(to_hex(g.n), 12, '0'))::uuid], 1, p.at, p.at
FROM (SELECT @org_id::uuid AS org_id, @id_prefix::text AS id_prefix, @now::timestamptz AS at, @count::int AS count) AS p
CROSS JOIN LATERAL generate_series(0, p.count - 1) AS g (n);

-- name: SeedChildProjects :exec
-- Writes count Projects below each of the Projects whose ids start with parent_prefix, named c<n>, with ids of the series of
-- child_prefix: the m-th parent's n-th child has the number m * count + n.
INSERT INTO kernel.projects (org_id, id, parent_id, name, path, ancestors, depth, created_at, updated_at)
SELECT up.org_id, (p.child_prefix || lpad(to_hex(row_number() OVER (ORDER BY up.id, g.n) - 1), 12, '0'))::uuid, up.id, 'c' || g.n,
       up.path || ('/c' || g.n)::bytea, up.ancestors, up.depth + 1, p.at, p.at
FROM (SELECT @org_id::uuid AS org_id, @child_prefix::text AS child_prefix, @parent_prefix::text AS parent_prefix, @now::timestamptz AS at,
             @count::int AS count) AS p
JOIN kernel.projects AS up ON up.org_id = p.org_id AND up.id::text LIKE p.parent_prefix || '%'
CROSS JOIN LATERAL generate_series(0, p.count - 1) AS g (n);

-- name: FixChildAncestors :exec
-- Adds each Project's own id at the end of its ancestors, for the Projects SeedChildProjects wrote with their parent's.
UPDATE kernel.projects SET ancestors = ancestors || id WHERE org_id = @org_id AND id::text LIKE @prefix::text || '%';

-- name: SeedResources :exec
-- Writes count resources of one kind in one Organization in one statement, spread over the Projects named in turn, with the ids
-- of a series (as SeedTopProjects).
INSERT INTO kernel.resources (org_id, id, kind_name, project_id, visibility, created_at, updated_at)
SELECT p.org_id, (p.id_prefix || lpad(to_hex(g.n), 12, '0'))::uuid, p.kind_name, p.project_ids[1 + g.n % cardinality(p.project_ids)], 'private', p.at, p.at
FROM (SELECT @org_id::uuid AS org_id, @id_prefix::text AS id_prefix, @kind_name::text AS kind_name, @project_ids::uuid[] AS project_ids, @now::timestamptz AS at,
             @count::int AS count) AS p
CROSS JOIN LATERAL generate_series(0, p.count - 1) AS g (n);

-- name: SeedAliases :exec
-- Writes count old paths of one Organization in one statement, old/<n>, leading to the Projects named in turn, one microsecond apart,
-- with the ids of a series (as SeedTopProjects).
INSERT INTO kernel.project_aliases (org_id, id, path, project_id, created_at)
SELECT p.org_id, (p.id_prefix || lpad(to_hex(g.n), 12, '0'))::uuid, ('old/' || g.n)::bytea, p.project_ids[1 + g.n % cardinality(p.project_ids)],
       p.at + g.n * interval '1 microsecond'
FROM (SELECT @org_id::uuid AS org_id, @id_prefix::text AS id_prefix, @project_ids::uuid[] AS project_ids, @now::timestamptz AS at,
             @count::int AS count) AS p
CROSS JOIN LATERAL generate_series(0, p.count - 1) AS g (n);

-- name: CountProjects :one
-- Counts the Projects of one Organization, for the tests of the writers.
SELECT count(*)::int FROM kernel.projects WHERE org_id = @org_id::uuid;

-- name: CountResources :one
-- Counts the resources of one Organization, for the tests of the writers.
SELECT count(*)::int FROM kernel.resources WHERE org_id = @org_id::uuid;

-- name: CountAliases :one
-- Counts the old paths of one Organization, for the tests of the writers.
SELECT count(*)::int FROM kernel.project_aliases WHERE org_id = @org_id::uuid;

-- name: ProjectShape :one
-- The depth of a Project and the number of its ancestors, for the tests of the writers.
SELECT depth, cardinality(ancestors)::int AS ancestors FROM kernel.projects WHERE org_id = @org_id::uuid AND id = @id::uuid;

-- name: TieProjects :exec
-- Makes two Projects each other's parent: rows that refer to each other in a circle, which no product statement writes.
UPDATE kernel.projects SET parent_id = CASE WHEN id = @first::uuid THEN @second::uuid ELSE @first::uuid END
WHERE org_id = @org_id AND id IN (@first::uuid, @second::uuid);
