-- The check of 0009 is proven on every row.
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_trigger_shape_check;
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_trigger_ref_kind_check;
