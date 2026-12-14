-- The write path of the software graph. Every statement names the Organization, takes a batch as arrays and runs in the
-- transaction of the work it records. A span is "begun here" when it began at the start of this transaction (now()) for the same
-- writer and request: no other transaction saw it, so a change of it is made in place and its end deletes it.

-- name: MissingNodes :many
-- The ids among those given that have no span holding now: the ends of an edge must be nodes that hold.
SELECT w.node_id::uuid AS node_id
FROM unnest(@node_ids::uuid[]) AS w (node_id)
WHERE NOT EXISTS (
    SELECT 1 FROM kernel.graph_nodes AS n
    WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz
);

-- name: ChangeNodesBegunHere :execrows
-- A node begun in this transaction whose properties or how changed is changed in place.
UPDATE kernel.graph_nodes AS n SET props = w.props, how = w.how
FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz
    AND n.begun_at = now() AND n.writer = @writer AND n.request = @request
    AND (n.props <> w.props OR n.how <> w.how);

-- name: EndChangedNodes :execrows
-- A node that holds from an earlier transaction and whose properties or how changed is ended now; InsertNodes begins its next span.
UPDATE kernel.graph_nodes AS n SET ended_at = now(), ended_request = @request::text
FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz
    AND (n.begun_at < now() OR n.writer <> @writer OR n.request <> @request)
    AND (n.props <> w.props OR n.how <> w.how);

-- name: InsertNodes :execrows
-- Begins a span for each node given that has none holding: a new node, or the next span of one ended above.
INSERT INTO kernel.graph_nodes (org_id, id, node_id, kind_name, key, props, how, writer, operation, request, ended_at)
SELECT @org_id, w.id, w.node_id, w.kind, w.key, w.props, w.how, @writer, @operation, @request, 'infinity'::timestamptz
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@node_ids::uuid[]) AS node_id, unnest(@kinds::text[]) AS kind, unnest(@keys::text[]) AS key, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
WHERE NOT EXISTS (
    SELECT 1 FROM kernel.graph_nodes AS n
    WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz
);

-- name: ChangeEdgesBegunHere :execrows
-- An edge begun in this transaction whose properties or how changed is changed in place.
UPDATE kernel.graph_edges AS e SET props = w.props, how = w.how
FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
WHERE e.org_id = @org_id AND e.from_id = w.from_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz AND e.to_id = w.to_id
    AND e.begun_at = now() AND e.writer = @writer AND e.request = @request
    AND (e.props <> w.props OR e.how <> w.how);

-- name: EndChangedEdges :execrows
-- An edge that holds from an earlier transaction and whose properties or how changed is ended now; InsertEdges begins its next span.
UPDATE kernel.graph_edges AS e SET ended_at = now(), ended_request = @request::text
FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
WHERE e.org_id = @org_id AND e.from_id = w.from_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz AND e.to_id = w.to_id
    AND (e.begun_at < now() OR e.writer <> @writer OR e.request <> @request)
    AND (e.props <> w.props OR e.how <> w.how);

-- name: InsertEdges :execrows
-- Begins a span for each edge given that has none holding.
INSERT INTO kernel.graph_edges (org_id, id, kind_name, from_id, to_id, props, how, writer, operation, request, ended_at)
SELECT @org_id, w.id, w.kind, w.from_id, w.to_id, w.props, w.how, @writer, @operation, @request, 'infinity'::timestamptz
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id, unnest(@props::jsonb[]) AS props, unnest(@hows::text[]) AS how) AS w
WHERE NOT EXISTS (
    SELECT 1 FROM kernel.graph_edges AS e
    WHERE e.org_id = @org_id AND e.from_id = w.from_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz AND e.to_id = w.to_id
);

-- name: LiveEdgesFrom :many
-- The ids of the edges that hold out of the nodes given, of the kinds given (pairs), at most @most of them: a walk of the key.
SELECT e.id FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@kinds::text[]) AS kind) AS w
JOIN kernel.graph_edges AS e ON e.org_id = @org_id AND e.from_id = w.node_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz
LIMIT @most;

-- name: LiveEdgesTo :many
-- The ids of the edges that hold into the nodes given, of the kinds given (pairs), at most @most of them.
SELECT e.id FROM (SELECT unnest(@node_ids::uuid[]) AS node_id, unnest(@kinds::text[]) AS kind) AS w
JOIN kernel.graph_edges AS e ON e.org_id = @org_id AND e.to_id = w.node_id AND e.kind_name = w.kind AND e.ended_at = 'infinity'::timestamptz
LIMIT @most;

-- name: LiveEdgeIDs :many
-- The ids of the edges that hold between the ends given, of the kinds given.
SELECT e.id FROM (SELECT unnest(@from_ids::uuid[]) AS from_id, unnest(@kinds::text[]) AS kind, unnest(@to_ids::uuid[]) AS to_id) AS w
JOIN kernel.graph_edges AS e ON e.org_id = @org_id AND e.from_id = w.from_id AND e.kind_name = w.kind
    AND e.ended_at = 'infinity'::timestamptz AND e.to_id = w.to_id;

-- name: DeleteEdgesBegunHere :execrows
-- Of the edges given, those begun in this transaction are deleted: no other transaction saw them.
DELETE FROM kernel.graph_edges AS e
WHERE e.org_id = @org_id AND e.id = ANY (@ids::uuid[]) AND e.begun_at = now() AND e.writer = @writer AND e.request = @request;

-- name: EndEdges :execrows
-- Of the edges given, those that hold are ended now.
UPDATE kernel.graph_edges AS e SET ended_at = now(), ended_request = @request::text
WHERE e.org_id = @org_id AND e.id = ANY (@ids::uuid[]) AND e.ended_at = 'infinity'::timestamptz;

-- name: DeleteNodesBegunHere :execrows
-- Of the nodes given, a span begun in this transaction is deleted.
DELETE FROM kernel.graph_nodes AS n
USING unnest(@node_ids::uuid[]) AS w (node_id)
WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz
    AND n.begun_at = now() AND n.writer = @writer AND n.request = @request;

-- name: EndNodes :execrows
-- Of the nodes given, the span that holds is ended now.
UPDATE kernel.graph_nodes AS n SET ended_at = now(), ended_request = @request::text
FROM unnest(@node_ids::uuid[]) AS w (node_id)
WHERE n.org_id = @org_id AND n.node_id = w.node_id AND n.ended_at = 'infinity'::timestamptz;
