ALTER TABLE probe.things ADD COLUMN parent_id uuid DEFAULT '00000000-0000-0000-0000-000000000001';

ALTER TABLE probe.things ADD CONSTRAINT things_parent_fkey FOREIGN KEY (org_id, parent_id) REFERENCES probe.parents (org_id, id) NOT VALID;
