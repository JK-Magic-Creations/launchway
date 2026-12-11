ALTER TABLE probe.things ADD CONSTRAINT things_ts_check CHECK (name @@ name) NOT VALID;
