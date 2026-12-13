ALTER TABLE probe.things ADD CONSTRAINT things_name_check CHECK (length(name) <= 200) NOT VALID;
