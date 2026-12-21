-- Every row the column has was written after its check was added, so validating it holds the whole table to the shape.
ALTER TABLE kernel.blob_growing VALIDATE CONSTRAINT blob_growing_digest_state_sealed_check;
