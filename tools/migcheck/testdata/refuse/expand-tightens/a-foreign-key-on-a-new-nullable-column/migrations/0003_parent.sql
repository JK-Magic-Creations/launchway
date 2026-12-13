ALTER TABLE probe.things ADD COLUMN parent_id uuid;

ALTER TABLE probe.things ADD CONSTRAINT things_parent_fkey FOREIGN KEY (org_id, parent_id) REFERENCES probe.parents (org_id, id) NOT VALID;
