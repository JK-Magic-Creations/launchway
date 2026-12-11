ALTER TABLE probe.things ADD CONSTRAINT things_xml_check CHECK (query_to_xml('select 1', false, false, '') IS NOT NULL) NOT VALID;
