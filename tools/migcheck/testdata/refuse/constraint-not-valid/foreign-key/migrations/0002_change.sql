ALTER TABLE probe.things ADD COLUMN parent_id uuid;

ALTER TABLE probe.things ADD CONSTRAINT things_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES probe.things (id);
