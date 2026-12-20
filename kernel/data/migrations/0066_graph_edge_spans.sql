-- How many spans an edge has had: the span of an edge counts itself and the spans of the same edge (kind, from, to) before it. The
-- count is what bounds a flapping edge in one probe, without reading its history: the writer reads the last span of the edge, which
-- the key of the edges already finds, and refuses a next span past the setting MaxEdgeSpans. A span that was reopened keeps its count.
-- Every span of an edge written before this column counts one, which is the least it can be.
ALTER TABLE kernel.graph_edges ADD COLUMN spans int NOT NULL DEFAULT 1;
ALTER TABLE kernel.graph_edges ADD CONSTRAINT graph_edges_spans_check CHECK (spans >= 1);

COMMENT ON COLUMN kernel.graph_edges.spans IS 'class=operational; note=how many spans this edge has had, this one included';

-- The last span of one edge (kind, from, to) is one probe of this key, a step backward from the end: the writer reads it to reopen a
-- span that ended a moment ago and to count the spans of an edge, whatever else the node holds.
CREATE INDEX graph_edges_org_id_from_id_kind_name_to_id_ended_at_idx ON kernel.graph_edges (org_id, from_id, kind_name, to_id, ended_at);
