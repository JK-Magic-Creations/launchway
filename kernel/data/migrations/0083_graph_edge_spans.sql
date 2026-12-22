-- How many spans an edge has had: the span of an edge counts itself and the spans of the same edge (kind, from, to) before it. The
-- count is what bounds a flapping edge in one probe, without reading its history: the writer reads the last span of the edge and
-- refuses a next span past the setting MaxEdgeSpans. A span that was reopened keeps its count. The column is nullable, since a build
-- that does not know it writes none: a span with no count counts one, which is the least it can be. The key that finds the last span
-- of an edge in one probe is built in 0085, concurrently, on the ends of the edge and the time its span ended (fixed-size columns, so an older build is not held back by it); the kind of the edge is a filter: the scan starts at the newest span between the two nodes and stops at the first of the kind, so it reads past only the spans of other kinds between the same two nodes, never the many spans of the edge itself.
ALTER TABLE kernel.graph_edges ADD COLUMN spans int;

COMMENT ON COLUMN kernel.graph_edges.spans IS 'class=operational; note=how many spans this edge has had, this one included, and a span with none counts one';
