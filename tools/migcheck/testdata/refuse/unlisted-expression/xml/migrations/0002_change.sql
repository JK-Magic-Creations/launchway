ALTER TABLE probe.things ADD CONSTRAINT things_x_check CHECK (xmlelement(name a) IS NOT NULL) NOT VALID;
