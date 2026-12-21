INSERT INTO kernel.blob_quota_slices (org_id, id, slice, free_bytes, free_objects)
SELECT o, gen_random_uuid(), s, 1 << 30, 1 << 20
FROM (SELECT gen_random_uuid() AS o FROM generate_series(1, %d)) other, generate_series(0, %d - 1) s
