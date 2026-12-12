-- The drop runs before the add, so the name is free again; the new CHECK is the same envelope, its terms in the other order.
ALTER TABLE probe.t DROP CONSTRAINT t_v_sealed_check, ADD CONSTRAINT t_v_sealed_check CHECK (get_byte(v_sealed, 0) = 1 AND octet_length(v_sealed) >= 62) NOT VALID;
