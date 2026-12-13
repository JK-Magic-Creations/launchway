CREATE INDEX CONCURRENTLY IF NOT EXISTS t_part ON probe.t (org_id) WHERE (note::int4) > 0;
