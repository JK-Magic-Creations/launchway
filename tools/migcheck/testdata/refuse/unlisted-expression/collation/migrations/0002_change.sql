ALTER TABLE probe.things ADD CONSTRAINT things_c_check CHECK (name COLLATE "C" > 'a') NOT VALID;
