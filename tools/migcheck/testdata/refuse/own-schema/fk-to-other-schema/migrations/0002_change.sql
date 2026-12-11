ALTER TABLE probe.things ADD COLUMN ref_id uuid;

ALTER TABLE probe.things ADD CONSTRAINT things_ref_fkey FOREIGN KEY (org_id, ref_id) REFERENCES other.refs (org_id, id) NOT VALID;
