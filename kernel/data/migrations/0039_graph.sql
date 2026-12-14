-- The software graph of each Organization: typed things (nodes) and typed, directed relations between them (edges), recorded as a
-- side effect of the work that learns them, in the transaction of that work.
--
-- History is kept, never overwritten: each row is one span of a node or an edge, from begun_at to ended_at. A span that still holds
-- has ended_at = 'infinity'. A change of what is known about a thing ends its span and begins another, so "what held at a time t" is
-- the span with begun_at <= t < ended_at, and "what changed between two times" is the spans that began or ended between them. Only
-- the erasure of the Organization deletes rows, and a span begun and changed in one transaction, which no other transaction saw.
--
-- A node is named by its kind (kind_name) and its key, the stable external name of the thing (a repository's path, an image's digest). node_id is
-- derived from the Organization, the kind and the key (kernel/records/graph.NodeID), so the same thing recorded twice is one node and an edge
-- names its ends without reading them. At most one span of a node holds at a time (graph_nodes_org_id_node_id_ended_at_key).
--
-- An edge goes from from_id to to_id, both node ids. At most one span of an edge of one kind between two nodes holds at a time
-- (graph_edges_org_id_from_id_kind_name_ended_at_to_id_key); that key is also the index of the walk out of a node, and the next index the
-- walk into one. Every span says how it was established (how) and which call of which writer recorded it (writer, operation,
-- request; begun_at is the start of the writing transaction, the time the ledger stamps the call's entries with), and which call
-- ended it (ended_request). The entries of the ledger that record the call are those of the same request and transaction time.
CREATE TABLE kernel.graph_nodes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    node_id uuid NOT NULL,
    kind_name text NOT NULL,
    key text NOT NULL,
    props jsonb NOT NULL DEFAULT '{}',
    how text NOT NULL,
    writer text NOT NULL,
    operation text NOT NULL,
    request text NOT NULL,
    begun_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz NOT NULL,
    ended_request text,
    CONSTRAINT graph_nodes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT graph_nodes_kind_name_check CHECK (length(kind_name) BETWEEN 3 AND 80 AND kind_name ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    CONSTRAINT graph_nodes_key_check CHECK (octet_length(key) BETWEEN 1 AND 512),
    CONSTRAINT graph_nodes_props_check CHECK (jsonb_typeof(props) = 'object' AND octet_length(props::text) <= 8192),
    CONSTRAINT graph_nodes_how_check CHECK (how IN ('observed', 'declared', 'rule', 'ai')),
    CONSTRAINT graph_nodes_writer_check CHECK (length(writer) BETWEEN 2 AND 40 AND writer ~ '^[a-z][a-z0-9_]*$'),
    CONSTRAINT graph_nodes_operation_check CHECK (length(operation) BETWEEN 1 AND 200),
    CONSTRAINT graph_nodes_request_check CHECK (length(request) BETWEEN 1 AND 200),
    CONSTRAINT graph_nodes_ended_request_check CHECK (ended_request IS NULL OR length(ended_request) BETWEEN 1 AND 200),
    CONSTRAINT graph_nodes_span_check CHECK (ended_at > begun_at)
);

CREATE UNIQUE INDEX graph_nodes_org_id_node_id_ended_at_key ON kernel.graph_nodes (org_id, node_id, ended_at);
CREATE INDEX graph_nodes_org_id_begun_at_id_idx ON kernel.graph_nodes (org_id, begun_at, id);
CREATE INDEX graph_nodes_org_id_ended_at_id_idx ON kernel.graph_nodes (org_id, ended_at, id);

SELECT kernel.wall('kernel.graph_nodes');

CREATE TABLE kernel.graph_edges (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    kind_name text NOT NULL,
    from_id uuid NOT NULL,
    to_id uuid NOT NULL,
    props jsonb NOT NULL DEFAULT '{}',
    how text NOT NULL,
    writer text NOT NULL,
    operation text NOT NULL,
    request text NOT NULL,
    begun_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz NOT NULL,
    ended_request text,
    CONSTRAINT graph_edges_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT graph_edges_kind_name_check CHECK (length(kind_name) BETWEEN 3 AND 80 AND kind_name ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'),
    CONSTRAINT graph_edges_props_check CHECK (jsonb_typeof(props) = 'object' AND octet_length(props::text) <= 8192),
    CONSTRAINT graph_edges_how_check CHECK (how IN ('observed', 'declared', 'rule', 'ai')),
    CONSTRAINT graph_edges_writer_check CHECK (length(writer) BETWEEN 2 AND 40 AND writer ~ '^[a-z][a-z0-9_]*$'),
    CONSTRAINT graph_edges_operation_check CHECK (length(operation) BETWEEN 1 AND 200),
    CONSTRAINT graph_edges_request_check CHECK (length(request) BETWEEN 1 AND 200),
    CONSTRAINT graph_edges_ended_request_check CHECK (ended_request IS NULL OR length(ended_request) BETWEEN 1 AND 200),
    CONSTRAINT graph_edges_span_check CHECK (ended_at > begun_at)
);

CREATE UNIQUE INDEX graph_edges_org_id_from_id_kind_name_ended_at_to_id_key ON kernel.graph_edges (org_id, from_id, kind_name, ended_at, to_id);
CREATE INDEX graph_edges_org_id_to_id_kind_name_ended_at_from_id_idx ON kernel.graph_edges (org_id, to_id, kind_name, ended_at, from_id);
CREATE INDEX graph_edges_org_id_begun_at_id_idx ON kernel.graph_edges (org_id, begun_at, id);
CREATE INDEX graph_edges_org_id_ended_at_id_idx ON kernel.graph_edges (org_id, ended_at, id);

SELECT kernel.wall('kernel.graph_edges');

COMMENT ON TABLE kernel.graph_nodes IS 'class=operational; about=the spans of the nodes of the software graph of each Organization: what thing was known, with which properties, from when to when, and who recorded it';
COMMENT ON COLUMN kernel.graph_nodes.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_nodes.id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_nodes.node_id IS 'class=operational; note=derived from the Organization, the kind and the key';
COMMENT ON COLUMN kernel.graph_nodes.kind_name IS 'class=operational; note=a kind a kernel part or a module declares';
COMMENT ON COLUMN kernel.graph_nodes.key IS 'class=operational; note=the stable external name of a thing of the platform (a path, a digest, a version), never the name or address of a person and never a secret (a person is named by the id the identity part gives them)';
COMMENT ON COLUMN kernel.graph_nodes.props IS 'class=operational; note=only the typed properties the kind declares, bounded';
COMMENT ON COLUMN kernel.graph_nodes.how IS 'class=operational';
COMMENT ON COLUMN kernel.graph_nodes.writer IS 'class=operational';
COMMENT ON COLUMN kernel.graph_nodes.operation IS 'class=operational; note=the name of an operation of the API, from the code';
COMMENT ON COLUMN kernel.graph_nodes.request IS 'class=operational; note=the id of the request or job, made by the server';
COMMENT ON COLUMN kernel.graph_nodes.begun_at IS 'class=operational';
COMMENT ON COLUMN kernel.graph_nodes.ended_at IS 'class=operational';
COMMENT ON COLUMN kernel.graph_nodes.ended_request IS 'class=operational; note=the id of the request or job, made by the server';

COMMENT ON TABLE kernel.graph_edges IS 'class=operational; about=the spans of the edges of the software graph of each Organization: which thing related to which, how, from when to when, and who recorded it';
COMMENT ON COLUMN kernel.graph_edges.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.kind_name IS 'class=operational; note=a kind a kernel part or a module declares';
COMMENT ON COLUMN kernel.graph_edges.from_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.to_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.props IS 'class=operational; note=only the typed properties the kind declares, bounded';
COMMENT ON COLUMN kernel.graph_edges.how IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.writer IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.operation IS 'class=operational; note=the name of an operation of the API, from the code';
COMMENT ON COLUMN kernel.graph_edges.request IS 'class=operational; note=the id of the request or job, made by the server';
COMMENT ON COLUMN kernel.graph_edges.begun_at IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.ended_at IS 'class=operational';
COMMENT ON COLUMN kernel.graph_edges.ended_request IS 'class=operational; note=the id of the request or job, made by the server';
