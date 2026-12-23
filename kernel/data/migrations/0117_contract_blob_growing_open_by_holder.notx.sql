CREATE INDEX CONCURRENTLY IF NOT EXISTS blob_growing_org_id_holder_name_idx ON kernel.blob_growing (org_id, holder_name) WHERE state = 'growing';
