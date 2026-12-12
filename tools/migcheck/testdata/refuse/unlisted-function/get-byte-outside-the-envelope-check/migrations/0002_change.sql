ALTER TABLE probe.things ADD CONSTRAINT things_first_byte_check CHECK (get_byte(name::bytea, 0) = 1) NOT VALID;
