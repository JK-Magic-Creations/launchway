INSERT INTO kernel.blob_quota_totals (org_id, id, used_bytes, used_objects, held_bytes, held_objects)
SELECT gen_random_uuid(), gen_random_uuid(), 0, 0, 0, 0 FROM generate_series(1, %d)
