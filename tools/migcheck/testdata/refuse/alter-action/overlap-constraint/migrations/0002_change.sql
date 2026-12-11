ALTER TABLE probe.things ADD CONSTRAINT things_excl EXCLUDE USING gist (name WITH =);
