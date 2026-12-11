CREATE TABLE probe.other (org_id uuid NOT NULL, id uuid NOT NULL, ref uuid, CONSTRAINT other_ref_fkey FOREIGN KEY (ref) REFERENCES kernel.schema_migrations (id));
