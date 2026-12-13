ALTER TABLE probe.things ADD COLUMN code text DEFAULT 'abc'::varchar(2);

ALTER TABLE probe.things ADD CONSTRAINT things_code_check CHECK (code = 'abc') NOT VALID;
