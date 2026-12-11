ALTER TABLE probe.things ADD CONSTRAINT things_slow_check CHECK (pg_sleep(1) IS NOT NULL) NOT VALID;
