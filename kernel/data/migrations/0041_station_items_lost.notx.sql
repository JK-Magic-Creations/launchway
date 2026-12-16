CREATE INDEX CONCURRENTLY IF NOT EXISTS station_items_org_id_lost_idx ON kernel.station_items (org_id, finished_at) WHERE outcome = 'lost' AND lost_notified_at IS NULL;
