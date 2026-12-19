ALTER TABLE probe.things ADD CONSTRAINT things_name_check CHECK (length(name) < 10) NOT VALID;
ALTER TABLE probe.things VALIDATE CONSTRAINT things_name_check;
