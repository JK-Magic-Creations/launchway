-- The quarantined objects of an Organization are few among its objects: each sweep asks for them, to have them read again.
CREATE INDEX CONCURRENTLY IF NOT EXISTS blob_objects_org_id_mismatch_idx ON kernel.blob_objects (org_id, id) WHERE state = 'live' AND content_check = 'mismatch';
