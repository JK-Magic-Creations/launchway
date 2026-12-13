ALTER TABLE probe.things ADD COLUMN code text DEFAULT 'abc';

ALTER TABLE probe.things ADD CONSTRAINT things_code_check CHECK (code::varchar(2) = 'abc') NOT VALID;
