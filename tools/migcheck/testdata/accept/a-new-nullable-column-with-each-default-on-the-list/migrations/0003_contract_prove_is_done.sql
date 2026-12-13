ALTER TABLE probe.things ADD CONSTRAINT things_is_done_check CHECK (is_done IS NOT NULL) NOT VALID;
