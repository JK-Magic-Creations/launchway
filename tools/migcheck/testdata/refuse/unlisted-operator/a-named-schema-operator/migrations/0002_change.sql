ALTER TABLE probe.things ADD CONSTRAINT things_op_check CHECK (name OPERATOR(public.===) name) NOT VALID;
