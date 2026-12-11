CREATE INDEX CONCURRENTLY IF NOT EXISTS things_name_idx ON probe.things (org_id, name);
CREATE INDEX CONCURRENTLY IF NOT EXISTS things_note_idx ON probe.things (org_id, note);
