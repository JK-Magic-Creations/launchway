-- The sealed state of a running digest has the shape of every sealed value (a version byte, then the envelope). The constraint is added
-- NOT VALID: every row the column has was written after it, and no older build writes the column.
ALTER TABLE kernel.blob_growing ADD CONSTRAINT blob_growing_digest_state_sealed_check CHECK (octet_length(digest_state_sealed) >= 62 AND get_byte(digest_state_sealed, 0) = 1) NOT VALID;
