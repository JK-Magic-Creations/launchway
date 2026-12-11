ALTER TABLE probe.things ADD CONSTRAINT things_f_check CHECK (public.f(name)) NOT VALID;
