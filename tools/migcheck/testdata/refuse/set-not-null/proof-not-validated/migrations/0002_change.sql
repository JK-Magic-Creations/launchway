ALTER TABLE probe.things ADD CONSTRAINT things_note_check CHECK (note IS NOT NULL) NOT VALID;

ALTER TABLE probe.things ALTER COLUMN note SET NOT NULL;
