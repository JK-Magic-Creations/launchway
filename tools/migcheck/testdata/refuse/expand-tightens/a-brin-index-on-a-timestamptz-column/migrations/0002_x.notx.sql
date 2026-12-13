CREATE INDEX CONCURRENTLY IF NOT EXISTS t_made_at_brin ON probe.t USING brin (made_at);
