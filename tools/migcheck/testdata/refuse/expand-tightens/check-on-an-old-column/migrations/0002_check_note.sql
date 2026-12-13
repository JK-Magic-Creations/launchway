ALTER TABLE probe.things ADD CONSTRAINT things_note_check CHECK (note <> '') NOT VALID;
