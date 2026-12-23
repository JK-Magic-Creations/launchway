-- The kind of the node at each end of an edge, as an id that an index can hold: out_far_id stands for the kind of the edge with the
-- kind of the node it goes into, in_far_id with the kind of the node it comes out of (kernel/records/graph.FarID, the one place
-- they are derived). A read that may return only some kinds of node walks the edges of those kinds alone, through the indexes of the
-- next files, instead of reading past the others. Both are nullable: a build that does not know them writes none, a row with none is
-- read through the partial indexes, and the look over every Organization after a change of build fills it. A read still compares the
-- real kinds, so an id is never what decides what is shown.
ALTER TABLE kernel.graph_edges ADD COLUMN out_far_id uuid;
ALTER TABLE kernel.graph_edges ADD COLUMN in_far_id uuid;

COMMENT ON COLUMN kernel.graph_edges.out_far_id IS 'class=operational; note=derived from the kind of the edge and of the node it goes into';
COMMENT ON COLUMN kernel.graph_edges.in_far_id IS 'class=operational; note=derived from the kind of the edge and of the node it comes out of';
