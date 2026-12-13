ALTER TABLE probe.things ADD CONSTRAINT things_parent_fkey FOREIGN KEY (org_id, parent_id) REFERENCES probe.parents (org_id, id) ON DELETE SET NULL (parent_id) NOT VALID;
