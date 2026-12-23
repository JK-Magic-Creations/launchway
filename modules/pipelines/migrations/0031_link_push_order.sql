-- A pipeline is started by the pushes made after it was linked to its repository: the link keeps the number of the last push at that moment, as
-- the Git module numbers them. A pipeline linked by an earlier build holds none, and every push starts it, as before: the first push has the number 1.
ALTER TABLE pipelines.pipelines ADD COLUMN linked_push_order int8;

COMMENT ON COLUMN pipelines.pipelines.linked_push_order IS 'class=operational; note=the number of the last push of the Organization when the pipeline was linked to its hosted repository: only a push with a larger one starts it';
