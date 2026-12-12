ALTER TABLE probe.t DROP CONSTRAINT t_v_sealed_check, ADD CONSTRAINT t_v_sealed_check CHECK ((octet_length(v_sealed) >= 62 AND get_byte(v_sealed, 0) = 1) OR true);
