CREATE INDEX CONCURRENTLY IF NOT EXISTS t_payload_n ON probe.t (((payload->>'n')::int4));
