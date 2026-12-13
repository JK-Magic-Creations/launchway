ALTER TABLE probe.things ADD COLUMN j jsonb DEFAULT '{"a":1}';

ALTER TABLE probe.things ADD CONSTRAINT things_j_check CHECK (j <> '{"a": 1}') NOT VALID;
