CREATE INDEX things_name_idx ON probe.things (name) WHERE pg_sleep(0) IS NOT NULL;
