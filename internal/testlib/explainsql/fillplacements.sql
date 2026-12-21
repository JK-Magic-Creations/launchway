INSERT INTO kernel.blob_placements (org_id, id, kind_name, store, allowed_stores, allowed_regions, retention_days, seal_mode, generation)
SELECT gen_random_uuid(), gen_random_uuid(), 'plan', 'fs', ARRAY['fs'], ARRAY[]::text[], 0, 'hosted', 1 FROM generate_series(1, %d)
