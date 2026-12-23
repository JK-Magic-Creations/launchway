-- The write path of the software graph. Every statement names the Organization, takes a batch as arrays and runs in the
-- transaction of the work it records. A span is "begun here" when it began at the start of this transaction (now()) for the same
-- writer and request: no other transaction saw it, so a change of it is made in place and its end deletes it. Each element of a
-- batch finds its span by one probe of a key, a LATERAL subquery with LIMIT 1 that names the element: the planner cannot turn the
-- batch into a scan of the table (a hash join over a batch of a thousand looks cheaper than a thousand probes to it when the table
-- is small, and costs the whole table each batch as it grows). A statement that changes spans then names them by id, a probe of
-- the primary key each.

-- name: MissingNodes :many
-- The ids among those given that have no span holding now: the ends of an edge must be nodes that hold. Each span found is locked
-- against its end (FOR KEY SHARE: ended_at is a column of a unique index) until the transaction ends, so a removal of the node and an
-- edge to it are made one after the other: the removal ends the edge, or the edge is refused. The ids are given in order. The span that
-- holds is the node's latest, and is found as that: a condition on ended_at alone lets a planner with no statistics yet (a first
-- large write) walk every holding span of the Organization for each node, and so do InsertNodes, EndChangedNodes and
-- NodesNotAsGiven.
SELECT w.node_id::uuid AS node_id
FROM unnest(@node_ids::uuid[]) AS w (node_id)
LEFT JOIN LATERAL (
    SELECT l.id FROM (
        SELECT n.id, n.ended_at FROM kernel.graph_nodes AS n
        WHERE n.org_id = @org_id AND n.node_id = w.node_id
        ORDER BY n.ended_at DESC
        LIMIT 1
        FOR KEY SHARE
    ) AS l WHERE l.ended_at = 'infinity'::timestamptz
) AS h ON true
WHERE h.id IS NULL;

-- name: LockNodes :many
-- The spans that hold of the nodes given, each locked for the rest of the transaction: a removal takes this before it looks at the
-- edges of the nodes, so an edge being written to one of them is either seen or waits and is refused. The ids are given in order.
SELECT w.node_id::uuid AS node_id FROM unnest(@node_ids::uuid[]) AS w (node_id)
CROSS JOIN LATERAL (
    SELECT l.id FROM (
        SELECT x.id, x.ended_at FROM kernel.graph_nodes AS x
        WHERE x.org_id = @org_id AND x.node_id = w.node_id
        ORDER BY x.ended_at DESC
        LIMIT 1
        FOR UPDATE
    ) AS l WHERE l.ended_at = 'infinity'::timestamptz
) AS h;

-- name: NodesNotAsGiven :many
-- After a write: the nodes of the batch that do not hold as given (another transaction wrote them while this one did: the write is
-- made again), and whether a transaction that began later has written them (is_late: this one's now() is before what it left, so it
-- runs again with a new one).
SELECT w.node_id::uuid AS node_id, (coalesce(h.begun_at > now(), false) OR l.ended_at IS NOT NULL)::boolean AS is_late
FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
LEFT JOIN LATERAL (
    SELECT l.id, l.props, l.how, l.begun_at FROM (
        SELECT n.id, n.props, n.how, n.begun_at, n.ended_at FROM kernel.graph_nodes AS n
        WHERE n.org_id = @org_id AND n.node_id = w.node_id
        ORDER BY n.ended_at DESC
        LIMIT 1
    ) AS l WHERE l.ended_at = 'infinity'::timestamptz
) AS h ON true
LEFT JOIN LATERAL (
    SELECT x.ended_at FROM kernel.graph_nodes AS x
    WHERE x.org_id = @org_id AND x.node_id = w.node_id AND x.ended_at > now() AND x.ended_at < 'infinity'::timestamptz
    LIMIT 1
) AS l ON true
WHERE h.id IS NULL OR h.props <> w.props OR h.how <> w.how OR l.ended_at IS NOT NULL;

-- name: EdgesNotAsGiven :many
-- NodesNotAsGiven for the edges of a batch.
SELECT (coalesce(h.begun_at > now(), false) OR l.ended_at IS NOT NULL)::boolean AS is_late
FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
LEFT JOIN LATERAL (
    SELECT e.id, e.props, e.how, e.begun_at FROM kernel.graph_edges AS e
    WHERE e.org_id = @org_id AND e.from_id = w.from_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz AND e.to_id = w.to_id
    LIMIT 1
) AS h ON true
LEFT JOIN LATERAL (
    SELECT x.ended_at FROM kernel.graph_edges AS x
    WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.to_id = w.to_id AND x.ended_at > now() AND x.ended_at < 'infinity'::timestamptz
    LIMIT 1
) AS l ON true
WHERE h.id IS NULL OR h.props <> w.props OR h.how <> w.how OR l.ended_at IS NOT NULL;

-- name: ChangeNodesBegunHere :execrows
-- A node begun in this transaction whose properties or how changed is changed in place. The spans are found by a probe each and
-- then named by id, both to the index and to the join, so no plan walks the nodes of the Organization.
WITH c AS MATERIALIZED (
    SELECT h.id, w.props, w.how
    FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
    CROSS JOIN LATERAL (
        SELECT l.id FROM (
            SELECT x.id, x.ended_at, x.begun_at, x.writer, x.request, x.props, x.how FROM kernel.graph_nodes AS x
            WHERE x.org_id = @org_id AND x.node_id = w.node_id
            ORDER BY x.ended_at DESC
            LIMIT 1
        ) AS l WHERE l.ended_at = 'infinity'::timestamptz AND l.begun_at = now() AND l.writer = @writer::text AND l.request = @request::text
            AND (l.props <> w.props OR l.how <> w.how)
    ) AS h
)
UPDATE kernel.graph_nodes AS n SET props = c.props, how = c.how
FROM c
WHERE n.org_id = @org_id AND n.id = ANY (ARRAY(SELECT c.id FROM c)) AND n.id = c.id;

-- name: EndChangedNodes :execrows
-- A node that holds from an earlier transaction and whose properties or how changed is ended now; InsertNodes begins its next span.
UPDATE kernel.graph_nodes AS n SET ended_at = now(), ended_request = @request::text
WHERE n.org_id = @org_id AND (n.ended_at = 'infinity'::timestamptz) IS TRUE AND n.id = ANY (ARRAY(
    SELECT h.id
    FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
    CROSS JOIN LATERAL (
        SELECT x.id, x.props, x.how, x.begun_at, x.writer, x.request, x.ended_at FROM kernel.graph_nodes AS x
        WHERE x.org_id = @org_id AND x.node_id = w.node_id
        ORDER BY x.ended_at DESC
        LIMIT 1
    ) AS h
    WHERE h.ended_at = 'infinity'::timestamptz AND (h.begun_at < now() OR h.writer <> @writer::text OR h.request <> @request::text) AND (h.props <> w.props OR h.how <> w.how)
));

-- name: InsertNodes :execrows
-- Begins a span for each node given that has none holding: a new node, or the next span of one ended above.
INSERT INTO kernel.graph_nodes (org_id, id, node_id, kind_name, key, props, how, writer, operation, request, ended_at)
SELECT @org_id, w.id, w.node_id, w.kind, w.key, w.props, w.how, @writer, @operation, @request, 'infinity'::timestamptz
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@node_ids::uuid[]) AS node_id, unnest(@kinds::text[]) AS kind, unnest(@keys::text[]) AS key, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
LEFT JOIN LATERAL (
    SELECT l.id FROM (
        SELECT n.id, n.ended_at FROM kernel.graph_nodes AS n
        WHERE n.org_id = @org_id AND n.node_id = w.node_id
        ORDER BY n.ended_at DESC
        LIMIT 1
    ) AS l WHERE l.ended_at = 'infinity'::timestamptz
) AS h ON true
WHERE h.id IS NULL
ON CONFLICT DO NOTHING;

-- name: ChangeEdgesBegunHere :execrows
-- An edge begun in this transaction whose properties or how changed is changed in place.
WITH c AS MATERIALIZED (
    SELECT h.id, w.props, w.how
    FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
    CROSS JOIN LATERAL (
        SELECT x.id FROM kernel.graph_edges AS x
        WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.ended_at = 'infinity'::timestamptz AND x.to_id = w.to_id
            AND x.begun_at = now() AND x.writer = @writer AND x.request = @request AND (x.props <> w.props OR x.how <> w.how)
        LIMIT 1
    ) AS h
)
UPDATE kernel.graph_edges AS e SET props = c.props, how = c.how
FROM c
WHERE e.org_id = @org_id AND e.id = ANY (ARRAY(SELECT c.id FROM c)) AND e.id = c.id;

-- name: EndChangedEdges :execrows
-- An edge that holds from an earlier transaction and whose properties or how changed is ended now; InsertEdges begins its next span.
UPDATE kernel.graph_edges AS e SET ended_at = now(), ended_request = @request::text
WHERE e.org_id = @org_id AND (e.ended_at = 'infinity'::timestamptz) IS TRUE AND e.id = ANY (ARRAY(
    SELECT h.id
    FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
    CROSS JOIN LATERAL (
        SELECT x.id, x.props, x.how, x.begun_at, x.writer, x.request FROM kernel.graph_edges AS x
        WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.ended_at = 'infinity'::timestamptz AND x.to_id = w.to_id
        LIMIT 1
    ) AS h
    WHERE (h.begun_at < now() OR h.writer <> @writer::text OR h.request <> @request::text) AND (h.props <> w.props OR h.how <> w.how)
));

-- name: ReopenEdges :execrows
-- An edge whose last span ended within the gap and whose properties and how are those now given is reopened: the span holds again
-- and no row is added, so an edge that comes and goes does not grow the table by a row each time. The last span of an edge is one
-- probe of graph_edges_org_id_from_id_to_id_ended_at_idx (the kind of the edge is a filter: the scan starts at the newest span between the two nodes and stops at the first of the kind, so it reads past only the spans of other kinds between the same two nodes, never the many spans of the edge itself). An edge that holds is left as it is.
UPDATE kernel.graph_edges AS e SET ended_at = 'infinity'::timestamptz, ended_request = NULL
WHERE e.org_id = @org_id AND e.ended_at < 'infinity'::timestamptz AND e.id = ANY (ARRAY(
    SELECT h.id
    FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
    CROSS JOIN LATERAL (
        SELECT x.id, x.ended_at, x.props, x.how FROM kernel.graph_edges AS x
        WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.to_id = w.to_id
        ORDER BY x.ended_at DESC
        LIMIT 1
    ) AS h
    WHERE h.ended_at < 'infinity'::timestamptz AND h.ended_at >= now() - make_interval(secs => @gap_seconds::float8) AND h.props = w.props AND h.how = w.how
));

-- name: ReopenEdgesAtTheCap :execrows
-- Of the edges given, those that hold no span and whose last is the most they may have are held by that span again, whatever the
-- gap: what an edge that evidence says does at the limit, where a next span would be refused.
UPDATE kernel.graph_edges AS e SET ended_at = 'infinity'::timestamptz, ended_request = NULL
WHERE e.org_id = @org_id AND e.ended_at < 'infinity'::timestamptz AND e.id = ANY (ARRAY(
    SELECT h.id
    FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id) AS w
    CROSS JOIN LATERAL (
        SELECT x.id, x.ended_at, x.spans FROM kernel.graph_edges AS x
        WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.to_id = w.to_id
        ORDER BY x.ended_at DESC
        LIMIT 1
    ) AS h
    WHERE h.ended_at < 'infinity'::timestamptz AND h.spans >= @most::int
));

-- name: EdgeAtTheCap :many
-- The kind of an edge among those given that holds no span and whose last span is the most it may have: a next span is refused.
SELECT h.kind_name FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id) AS w
CROSS JOIN LATERAL (
    SELECT x.kind_name, x.ended_at, x.spans FROM kernel.graph_edges AS x
    WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.to_id = w.to_id
    ORDER BY x.ended_at DESC
    LIMIT 1
) AS h
WHERE h.ended_at < 'infinity'::timestamptz AND h.spans >= @most::int
LIMIT 1;

-- name: InsertEdges :execrows
-- Begins a span for each edge given that has none holding, counting the spans of the edge: one more than its last.
INSERT INTO kernel.graph_edges (org_id, id, kind_name, from_id, to_id, out_far_id, in_far_id, props, how, writer, operation, request, ended_at, spans)
SELECT @org_id, w.id, w.kind, w.from_id, w.to_id, w.out_far_id, w.in_far_id, w.props, w.how, @writer, @operation, @request, 'infinity'::timestamptz, coalesce(p.spans, 0) + 1
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how,
    unnest(@out_far_ids::uuid[]) AS out_far_id, unnest(@in_far_ids::uuid[]) AS in_far_id) AS w
LEFT JOIN LATERAL (
    SELECT x.id, x.ended_at, x.spans FROM kernel.graph_edges AS x
    WHERE x.org_id = @org_id AND x.from_id = w.from_id AND x.kind_name = w.kind AND x.to_id = w.to_id
    ORDER BY x.ended_at DESC
    LIMIT 1
) AS p ON true
WHERE p.id IS NULL OR p.ended_at < 'infinity'::timestamptz
ON CONFLICT DO NOTHING;

-- name: RecreatedNodes :many
-- Of the nodes given, those that hold no span now but had one: a write is about to begin the node again. Each is one probe of the
-- last span of the node in graph_nodes_org_id_node_id_ended_at_key.
SELECT w.node_id::uuid AS node_id
FROM unnest(@node_ids::uuid[]) AS w (node_id)
CROSS JOIN LATERAL (
    SELECT n.ended_at FROM kernel.graph_nodes AS n
    WHERE n.org_id = @org_id AND n.node_id = w.node_id
    ORDER BY n.ended_at DESC
    LIMIT 1
) AS h
WHERE h.ended_at < 'infinity'::timestamptz;

-- name: LiveEdgesFrom :many
-- The ids of the edges that hold out of the nodes given, of the kinds given (pairs), at most @most of them: a walk of the key.
SELECT h.id FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@kinds::text[]) AS kind) AS w
CROSS JOIN LATERAL (
    SELECT e.id FROM kernel.graph_edges AS e
    WHERE e.org_id = @org_id AND e.from_id = w.node_id AND e.kind_name = w.kind AND e.ended_at >= 'infinity'::timestamptz
    ORDER BY e.ended_at, e.to_id
    LIMIT @most
) AS h
LIMIT @most;

-- name: LiveEdgesTo :many
-- The ids of the edges that hold into the nodes given, of the kinds given (pairs), at most @most of them.
SELECT h.id FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@kinds::text[]) AS kind) AS w
CROSS JOIN LATERAL (
    SELECT e.id FROM kernel.graph_edges AS e
    WHERE e.org_id = @org_id AND e.to_id = w.node_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz
    ORDER BY e.ended_at, e.from_id
    LIMIT @most
) AS h
LIMIT @most;

-- name: LiveEdgeIDs :many
-- The ids of the edges that hold between the ends given, of the kinds given.
SELECT h.id FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id) AS w
CROSS JOIN LATERAL (
    SELECT e.id FROM kernel.graph_edges AS e
    WHERE e.org_id = @org_id AND e.from_id = w.from_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz AND e.to_id = w.to_id
    LIMIT 1
) AS h;

-- name: DeleteEdgesBegunHere :execrows
-- Of the edges given, those begun in this transaction are deleted: no other transaction saw them.
DELETE FROM kernel.graph_edges AS e
WHERE e.org_id = @org_id AND e.id = ANY (@ids::uuid[]) AND (e.begun_at = now()) IS TRUE AND e.writer = @writer AND e.request = @request;

-- name: EndEdges :execrows
-- Of the edges given, those that hold are ended now.
UPDATE kernel.graph_edges AS e SET ended_at = now(), ended_request = @request::text
WHERE e.org_id = @org_id AND e.id = ANY (@ids::uuid[]) AND (e.ended_at = 'infinity'::timestamptz) IS TRUE;

-- name: DeleteNodesBegunHere :execrows
-- Of the nodes given, a span begun in this transaction is deleted.
DELETE FROM kernel.graph_nodes AS n
WHERE n.org_id = @org_id AND (n.begun_at = now()) IS TRUE AND n.id = ANY (ARRAY(
    SELECT h.id FROM unnest(@node_ids::uuid[]) AS w (node_id)
    CROSS JOIN LATERAL (
        SELECT l.id FROM (
            SELECT x.id, x.ended_at, x.begun_at, x.writer, x.request FROM kernel.graph_nodes AS x
            WHERE x.org_id = @org_id AND x.node_id = w.node_id
            ORDER BY x.ended_at DESC
            LIMIT 1
        ) AS l WHERE l.ended_at = 'infinity'::timestamptz AND l.begun_at = now() AND l.writer = @writer::text AND l.request = @request::text
    ) AS h
));

-- name: EndNodes :execrows
-- Of the nodes given, the span that holds is ended now.
UPDATE kernel.graph_nodes AS n SET ended_at = now(), ended_request = @request::text
WHERE n.org_id = @org_id AND (n.ended_at = 'infinity'::timestamptz) IS TRUE AND n.id = ANY (ARRAY(
    SELECT h.id FROM unnest(@node_ids::uuid[]) AS w (node_id)
    CROSS JOIN LATERAL (
        SELECT l.id FROM (
            SELECT x.id, x.ended_at FROM kernel.graph_nodes AS x
            WHERE x.org_id = @org_id AND x.node_id = w.node_id
            ORDER BY x.ended_at DESC
            LIMIT 1
        ) AS l WHERE l.ended_at = 'infinity'::timestamptz
    ) AS h
));

-- The reads of the software graph. Each runs after tenancy.HoldToIndexes, so its plan is a walk of the index named and nothing
-- else; each is bounded by its LIMIT or by one node. A span holds at a time t when begun_at <= t < ended_at. Each returns ends_at,
-- the end of a span, or the last day of the year 9999 while it holds, which the program reads as no end.

-- The walks of one node's edges are ordered by (ended_at, other end) although what holds all ends at infinity, and say what holds
-- as a range of ended_at (nothing ends after infinity): an equality would let the planner drop ended_at from the order and take the
-- index of the last span between two nodes, whose scan would read every ended span and every other kind.

-- name: GraphNodeHolding :many
-- The span of a node that holds now: one probe of graph_nodes_org_id_node_id_ended_at_key.
SELECT node_id, kind_name, key, props::text AS props, how, writer, operation, request, begun_at, LEAST(ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, ended_request
FROM kernel.graph_nodes
WHERE org_id = @org_id AND node_id = @node_id AND ended_at = 'infinity'::timestamptz;

-- name: GraphNodesHolding :many
-- The spans of the nodes given that hold now, one probe of graph_nodes_org_id_node_id_ended_at_key for each: the batch is bounded by
-- the caller.
SELECT h.node_id, h.kind_name, h.key, h.props::text AS props
FROM unnest(@node_ids::uuid[]) AS w (node_id)
CROSS JOIN LATERAL (
    SELECT n.node_id, n.kind_name, n.key, n.props FROM kernel.graph_nodes AS n
    WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz
    LIMIT 1
) AS h;

-- name: GraphNodeAt :many
-- The first span of a node that ends after a time (graph_nodes_org_id_node_id_ended_at_key): it holds at that time when it began by
-- then, and otherwise the node did not hold then.
SELECT node_id, kind_name, key, props::text AS props, how, writer, operation, request, begun_at, LEAST(ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, ended_request
FROM kernel.graph_nodes
WHERE org_id = @org_id AND node_id = @node_id AND ended_at > @at::timestamptz
ORDER BY ended_at
LIMIT 1;

-- name: GraphOutHolding :many
-- The edges of a kind out of a node that hold now, after a cursor, in the order of the other end
-- (graph_edges_org_id_from_id_kind_name_ended_at_to_id_key), each with the kind and key of the other end (one probe of the nodes).
-- A read at a time drops those begun after it in the program, so the statement reads no row it does not return.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM kernel.graph_edges AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.to_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE e.org_id = @org_id AND e.from_id = @node_id AND e.kind_name = @kind AND (e.ended_at, e.to_id) > ('infinity'::timestamptz, @after_id::uuid)
ORDER BY e.ended_at, e.to_id
LIMIT @page_size::int;

-- name: GraphOutEndedAfter :many
-- The edges of a kind out of a node that ended after a time, after a cursor, in the order of their end and the other end (the same
-- index, a range of ended_at); the program drops those begun after the time.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM kernel.graph_edges AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.to_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE e.org_id = @org_id AND e.from_id = @node_id AND e.kind_name = @kind AND e.ended_at > @at::timestamptz AND e.ended_at < 'infinity'::timestamptz
    AND (e.ended_at, e.to_id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY e.ended_at, e.to_id
LIMIT @page_size::int;

-- name: GraphInHolding :many
-- The edges of a kind into a node that hold now (graph_edges_org_id_to_id_kind_name_ended_at_from_id_idx).
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM kernel.graph_edges AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.from_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE e.org_id = @org_id AND e.to_id = @node_id AND e.kind_name = @kind AND (e.ended_at, e.from_id) > ('infinity'::timestamptz, @after_id::uuid)
ORDER BY e.ended_at, e.from_id
LIMIT @page_size::int;

-- name: GraphInEndedAfter :many
-- The edges of a kind into a node that ended after a time.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM kernel.graph_edges AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.from_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE e.org_id = @org_id AND e.to_id = @node_id AND e.kind_name = @kind AND e.ended_at > @at::timestamptz AND e.ended_at < 'infinity'::timestamptz
    AND (e.ended_at, e.from_id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY e.ended_at, e.from_id
LIMIT @page_size::int;

-- name: GraphFrontierOut :many
-- One step of a walk: the edges of the kinds given out of the nodes given that end after a time (hold now, with the time far
-- ahead), at most @most of them (the program drops those begun after the time and counts them against the walk's budget), each pair of node and kind a walk of graph_edges_org_id_from_id_kind_name_ended_at_to_id_key.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (SELECT unnest(@node_ids::uuid[]) AS node_id) AS f
CROSS JOIN (SELECT unnest(@kinds::text[]) AS kind) AS k
JOIN LATERAL (
    SELECT x.* FROM kernel.graph_edges AS x
    WHERE x.org_id = @org_id AND x.from_id = f.node_id AND x.kind_name = k.kind AND x.ended_at > @at::timestamptz
    ORDER BY x.ended_at, x.to_id
    LIMIT @most::int
) AS e ON true
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.to_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
LIMIT @most::int;

-- name: GraphFrontierIn :many
-- One step of a walk against the direction of the edges (graph_edges_org_id_to_id_kind_name_ended_at_from_id_idx).
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (SELECT unnest(@node_ids::uuid[]) AS node_id) AS f
CROSS JOIN (SELECT unnest(@kinds::text[]) AS kind) AS k
JOIN LATERAL (
    SELECT x.* FROM kernel.graph_edges AS x
    WHERE x.org_id = @org_id AND x.to_id = f.node_id AND x.kind_name = k.kind AND x.ended_at > @at::timestamptz
    ORDER BY x.ended_at, x.from_id
    LIMIT @most::int
) AS e ON true
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.from_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
LIMIT @most::int;

-- name: GraphNodesBegun :many
-- The spans of nodes begun after a time and by another, after a cursor, in order (graph_nodes_org_id_begun_at_id_idx).
SELECT id, node_id, kind_name, key, props::text AS props, how, writer, operation, request, begun_at, LEAST(ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, ended_request
FROM kernel.graph_nodes
WHERE org_id = @org_id AND begun_at <= @until_at::timestamptz AND (begun_at, id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY begun_at, id
LIMIT @page_size::int;

-- name: GraphNodesEnded :many
-- The spans of nodes ended after a time and by another, after a cursor, in order (graph_nodes_org_id_ended_at_id_idx).
SELECT id, node_id, kind_name, key, props::text AS props, how, writer, operation, request, begun_at, LEAST(ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, ended_request
FROM kernel.graph_nodes
WHERE org_id = @org_id AND ended_at <= @until_at::timestamptz AND (ended_at, id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY ended_at, id
LIMIT @page_size::int;

-- name: GraphEdgesBegun :many
-- The spans of edges begun after a time and by another, after a cursor, in order (graph_edges_org_id_begun_at_id_idx).
SELECT id, kind_name, from_id, to_id, props::text AS props, how, writer, operation, request, begun_at, LEAST(ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, ended_request
FROM kernel.graph_edges
WHERE org_id = @org_id AND begun_at <= @until_at::timestamptz AND (begun_at, id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY begun_at, id
LIMIT @page_size::int;

-- name: GraphEdgesEnded :many
-- The spans of edges ended after a time and by another, after a cursor, in order (graph_edges_org_id_ended_at_id_idx).
SELECT id, kind_name, from_id, to_id, props::text AS props, how, writer, operation, request, begun_at, LEAST(ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, ended_request
FROM kernel.graph_edges
WHERE org_id = @org_id AND ended_at <= @until_at::timestamptz AND (ended_at, id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY ended_at, id
LIMIT @page_size::int;

-- name: GraphProjectsHolding :many
-- The keys of the nodes of Projects that hold now, after a node id, in the order of ids (graph_nodes_org_id_node_id_ended_at_idx, which
-- holds only the spans of those: the kind is written here, since a plan made for any kind could not use the index).
SELECT node_id, key FROM kernel.graph_nodes
WHERE org_id = @org_id AND kind_name = 'projects.project' AND ended_at = 'infinity'::timestamptz AND node_id > @after_id
ORDER BY node_id
LIMIT @page_size::int;

-- name: GraphOutHoldingAmong :many
-- GraphOutHolding for a reader of some kinds of node: the edges of each far id through its index
-- (graph_edges_org_id_from_id_out_far_id_ended_at_to_id_idx), and those not filled yet through the partial one, in one statement, so a row
-- filled between two pages is neither left out nor given twice. The real kinds are compared again: an id decides nothing.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM unnest(@far_ids::uuid[]) AS w (far)
        CROSS JOIN LATERAL (
            SELECT y.id, y.kind_name, y.from_id, y.to_id, y.props, y.how, y.writer, y.operation, y.request, y.begun_at, y.ended_at, y.ended_request FROM kernel.graph_edges AS y
            WHERE y.org_id = @org_id AND y.from_id = @node_id AND y.out_far_id = w.far AND y.kind_name = @kind AND (y.ended_at, y.to_id) > ('infinity'::timestamptz, @after_id::uuid)
            ORDER BY y.ended_at, y.to_id
            LIMIT @page_size::int
        ) AS x
        ORDER BY x.ended_at, x.to_id
        LIMIT @page_size::int)
    UNION ALL
    (SELECT u.id, u.kind_name, u.from_id, u.to_id, u.props, u.how, u.writer, u.operation, u.request, u.begun_at, u.ended_at, u.ended_request FROM kernel.graph_edges AS u
        WHERE u.org_id = @org_id AND u.from_id = @node_id AND u.out_far_id IS NULL AND u.kind_name = @kind AND (u.ended_at, u.to_id) > ('infinity'::timestamptz, @after_id::uuid)
            AND EXISTS (SELECT 1 FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = u.to_id AND a.kind_name = ANY (@allowed::text[]))
        ORDER BY u.ended_at, u.to_id
        LIMIT @page_size::int)
) AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.to_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE n.kind_name = ANY (@allowed::text[])
ORDER BY e.ended_at, e.to_id
LIMIT @page_size::int;

-- name: GraphOutEndedAfterAmong :many
-- GraphOutEndedAfter for a reader of some kinds of node.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM unnest(@far_ids::uuid[]) AS w (far)
        CROSS JOIN LATERAL (
            SELECT y.id, y.kind_name, y.from_id, y.to_id, y.props, y.how, y.writer, y.operation, y.request, y.begun_at, y.ended_at, y.ended_request FROM kernel.graph_edges AS y
            WHERE y.org_id = @org_id AND y.from_id = @node_id AND y.out_far_id = w.far AND y.kind_name = @kind AND y.ended_at > @at::timestamptz AND y.ended_at < 'infinity'::timestamptz AND (y.ended_at, y.to_id) > (@after_at::timestamptz, @after_id::uuid)
            ORDER BY y.ended_at, y.to_id
            LIMIT @page_size::int
        ) AS x
        ORDER BY x.ended_at, x.to_id
        LIMIT @page_size::int)
    UNION ALL
    (SELECT u.id, u.kind_name, u.from_id, u.to_id, u.props, u.how, u.writer, u.operation, u.request, u.begun_at, u.ended_at, u.ended_request FROM kernel.graph_edges AS u
        WHERE u.org_id = @org_id AND u.from_id = @node_id AND u.out_far_id IS NULL AND u.kind_name = @kind AND u.ended_at > @at::timestamptz AND u.ended_at < 'infinity'::timestamptz AND (u.ended_at, u.to_id) > (@after_at::timestamptz, @after_id::uuid)
            AND EXISTS (SELECT 1 FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = u.to_id AND a.kind_name = ANY (@allowed::text[]))
        ORDER BY u.ended_at, u.to_id
        LIMIT @page_size::int)
) AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.to_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE n.kind_name = ANY (@allowed::text[])
ORDER BY e.ended_at, e.to_id
LIMIT @page_size::int;

-- name: GraphFrontierOutAmong :many
-- GraphFrontierOut for a walk that may reach only some kinds of node: an edge to another kind is not read, so it takes none of
-- the budget.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM (SELECT unnest(@node_ids::uuid[]) AS node_id) AS f
        CROSS JOIN (SELECT unnest(@far_ids::uuid[]) AS far) AS w
        CROSS JOIN LATERAL (
            SELECT y.id, y.kind_name, y.from_id, y.to_id, y.props, y.how, y.writer, y.operation, y.request, y.begun_at, y.ended_at, y.ended_request FROM kernel.graph_edges AS y
            WHERE y.org_id = @org_id AND y.from_id = f.node_id AND y.out_far_id = w.far AND y.ended_at > @at::timestamptz AND y.kind_name = ANY (@kinds::text[])
            ORDER BY y.ended_at, y.to_id
            LIMIT @most::int
        ) AS x
        LIMIT @most::int)
    UNION ALL
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM (SELECT unnest(@node_ids::uuid[]) AS node_id) AS f
        CROSS JOIN LATERAL (
            SELECT u.id, u.kind_name, u.from_id, u.to_id, u.props, u.how, u.writer, u.operation, u.request, u.begun_at, u.ended_at, u.ended_request FROM kernel.graph_edges AS u
            WHERE u.org_id = @org_id AND u.from_id = f.node_id AND u.out_far_id IS NULL AND u.ended_at > @at::timestamptz AND u.kind_name = ANY (@kinds::text[])
                AND EXISTS (SELECT 1 FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = u.to_id AND a.kind_name = ANY (@allowed::text[]))
            ORDER BY u.ended_at, u.to_id
            LIMIT @most::int
        ) AS x
        LIMIT @most::int)
) AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.to_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE n.kind_name = ANY (@allowed::text[])
LIMIT @most::int;

-- name: GraphInHoldingAmong :many
-- GraphInHolding for a reader of some kinds of node: the edges of each far id through its index
-- (graph_edges_org_id_to_id_in_far_id_ended_at_from_id_idx), and those not filled yet through the partial one, in one statement, so a row
-- filled between two pages is neither left out nor given twice. The real kinds are compared again: an id decides nothing.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM unnest(@far_ids::uuid[]) AS w (far)
        CROSS JOIN LATERAL (
            SELECT y.id, y.kind_name, y.from_id, y.to_id, y.props, y.how, y.writer, y.operation, y.request, y.begun_at, y.ended_at, y.ended_request FROM kernel.graph_edges AS y
            WHERE y.org_id = @org_id AND y.to_id = @node_id AND y.in_far_id = w.far AND y.kind_name = @kind AND (y.ended_at, y.from_id) > ('infinity'::timestamptz, @after_id::uuid)
            ORDER BY y.ended_at, y.from_id
            LIMIT @page_size::int
        ) AS x
        ORDER BY x.ended_at, x.from_id
        LIMIT @page_size::int)
    UNION ALL
    (SELECT u.id, u.kind_name, u.from_id, u.to_id, u.props, u.how, u.writer, u.operation, u.request, u.begun_at, u.ended_at, u.ended_request FROM kernel.graph_edges AS u
        WHERE u.org_id = @org_id AND u.to_id = @node_id AND u.in_far_id IS NULL AND u.kind_name = @kind AND (u.ended_at, u.from_id) > ('infinity'::timestamptz, @after_id::uuid)
            AND EXISTS (SELECT 1 FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = u.from_id AND a.kind_name = ANY (@allowed::text[]))
        ORDER BY u.ended_at, u.from_id
        LIMIT @page_size::int)
) AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.from_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE n.kind_name = ANY (@allowed::text[])
ORDER BY e.ended_at, e.from_id
LIMIT @page_size::int;

-- name: GraphInEndedAfterAmong :many
-- GraphInEndedAfter for a reader of some kinds of node.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM unnest(@far_ids::uuid[]) AS w (far)
        CROSS JOIN LATERAL (
            SELECT y.id, y.kind_name, y.from_id, y.to_id, y.props, y.how, y.writer, y.operation, y.request, y.begun_at, y.ended_at, y.ended_request FROM kernel.graph_edges AS y
            WHERE y.org_id = @org_id AND y.to_id = @node_id AND y.in_far_id = w.far AND y.kind_name = @kind AND y.ended_at > @at::timestamptz AND y.ended_at < 'infinity'::timestamptz AND (y.ended_at, y.from_id) > (@after_at::timestamptz, @after_id::uuid)
            ORDER BY y.ended_at, y.from_id
            LIMIT @page_size::int
        ) AS x
        ORDER BY x.ended_at, x.from_id
        LIMIT @page_size::int)
    UNION ALL
    (SELECT u.id, u.kind_name, u.from_id, u.to_id, u.props, u.how, u.writer, u.operation, u.request, u.begun_at, u.ended_at, u.ended_request FROM kernel.graph_edges AS u
        WHERE u.org_id = @org_id AND u.to_id = @node_id AND u.in_far_id IS NULL AND u.kind_name = @kind AND u.ended_at > @at::timestamptz AND u.ended_at < 'infinity'::timestamptz AND (u.ended_at, u.from_id) > (@after_at::timestamptz, @after_id::uuid)
            AND EXISTS (SELECT 1 FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = u.from_id AND a.kind_name = ANY (@allowed::text[]))
        ORDER BY u.ended_at, u.from_id
        LIMIT @page_size::int)
) AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.from_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE n.kind_name = ANY (@allowed::text[])
ORDER BY e.ended_at, e.from_id
LIMIT @page_size::int;

-- name: GraphFrontierInAmong :many
-- GraphFrontierIn for a walk that may reach only some kinds of node: an edge to another kind is not read, so it takes none of
-- the budget.
SELECT e.id, e.kind_name, e.from_id, e.to_id, e.props::text AS props, e.how, e.writer, e.operation, e.request, e.begun_at, LEAST(e.ended_at, '9999-12-31T00:00:00Z'::timestamptz)::timestamptz AS ends_at, e.ended_request,
    n.kind_name AS end_kind, n.key AS end_key, n.gone AS end_gone
FROM (
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM (SELECT unnest(@node_ids::uuid[]) AS node_id) AS f
        CROSS JOIN (SELECT unnest(@far_ids::uuid[]) AS far) AS w
        CROSS JOIN LATERAL (
            SELECT y.id, y.kind_name, y.from_id, y.to_id, y.props, y.how, y.writer, y.operation, y.request, y.begun_at, y.ended_at, y.ended_request FROM kernel.graph_edges AS y
            WHERE y.org_id = @org_id AND y.to_id = f.node_id AND y.in_far_id = w.far AND y.ended_at > @at::timestamptz AND y.kind_name = ANY (@kinds::text[])
            ORDER BY y.ended_at, y.from_id
            LIMIT @most::int
        ) AS x
        LIMIT @most::int)
    UNION ALL
    (SELECT x.id, x.kind_name, x.from_id, x.to_id, x.props, x.how, x.writer, x.operation, x.request, x.begun_at, x.ended_at, x.ended_request FROM (SELECT unnest(@node_ids::uuid[]) AS node_id) AS f
        CROSS JOIN LATERAL (
            SELECT u.id, u.kind_name, u.from_id, u.to_id, u.props, u.how, u.writer, u.operation, u.request, u.begun_at, u.ended_at, u.ended_request FROM kernel.graph_edges AS u
            WHERE u.org_id = @org_id AND u.to_id = f.node_id AND u.in_far_id IS NULL AND u.ended_at > @at::timestamptz AND u.kind_name = ANY (@kinds::text[])
                AND EXISTS (SELECT 1 FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = u.from_id AND a.kind_name = ANY (@allowed::text[]))
            ORDER BY u.ended_at, u.from_id
            LIMIT @most::int
        ) AS x
        LIMIT @most::int)
) AS e
JOIN LATERAL (
    SELECT m.kind_name, m.key, m.ended_at < 'infinity'::timestamptz AS gone FROM kernel.graph_nodes AS m WHERE m.org_id = @org_id AND m.node_id = e.from_id ORDER BY m.ended_at DESC LIMIT 1
) AS n ON true
WHERE n.kind_name = ANY (@allowed::text[])
LIMIT @most::int;

-- name: UnfilledEdges :many
-- A batch of edges with no far ids at or after a position of their index, with the kinds of the nodes at their ends (an end that
-- has no span has an empty kind). The position is told as text, since a span that still holds ends at infinity.
SELECT e.id, e.kind_name, e.from_id, e.ended_at::text AS ended, e.to_id,
    coalesce((SELECT a.kind_name FROM kernel.graph_nodes AS a WHERE a.org_id = @org_id AND a.node_id = e.from_id ORDER BY a.ended_at DESC LIMIT 1), '')::text AS from_kind,
    coalesce((SELECT b.kind_name FROM kernel.graph_nodes AS b WHERE b.org_id = @org_id AND b.node_id = e.to_id ORDER BY b.ended_at DESC LIMIT 1), '')::text AS to_kind
FROM kernel.graph_edges AS e
WHERE e.org_id = @org_id AND e.out_far_id IS NULL
    AND (e.from_id, e.ended_at, e.to_id) >= (@after_from::uuid, CAST(@after_ended::text AS timestamptz), @after_to::uuid)
ORDER BY e.from_id, e.ended_at, e.to_id
LIMIT @most::int;

-- name: FillEdgeFarIDs :execrows
UPDATE kernel.graph_edges AS e SET out_far_id = w.out_far_id, in_far_id = w.in_far_id
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@out_far_ids::uuid[]) AS out_far_id, unnest(@in_far_ids::uuid[]) AS in_far_id) AS w
WHERE e.org_id = @org_id AND e.id = ANY (@ids::uuid[]) AND e.id = w.id;
