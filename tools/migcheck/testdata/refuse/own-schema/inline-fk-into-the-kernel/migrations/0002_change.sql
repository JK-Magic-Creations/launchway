CREATE TABLE probe.other (org_id uuid NOT NULL, id uuid NOT NULL, ref uuid REFERENCES kernel.schema_migrations (id));
