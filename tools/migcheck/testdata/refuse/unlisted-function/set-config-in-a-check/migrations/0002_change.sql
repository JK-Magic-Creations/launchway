ALTER TABLE probe.things ADD CONSTRAINT things_bound_check CHECK (set_config('launchway.org', 'x', false) IS NOT NULL) NOT VALID;
