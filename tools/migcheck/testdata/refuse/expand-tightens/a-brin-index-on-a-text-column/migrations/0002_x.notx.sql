CREATE INDEX CONCURRENTLY IF NOT EXISTS t_note_brin ON probe.t USING brin (note);
