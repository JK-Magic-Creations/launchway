ALTER TABLE probe.things ADD CONSTRAINT things_reg_check CHECK ('pg_class'::regclass IS NOT NULL) NOT VALID;
