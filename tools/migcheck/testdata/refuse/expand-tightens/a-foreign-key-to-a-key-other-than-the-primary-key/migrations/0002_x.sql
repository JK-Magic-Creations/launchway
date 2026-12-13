CREATE TABLE probe.child (org_id uuid NOT NULL, id uuid NOT NULL, slug text, CONSTRAINT child_pkey PRIMARY KEY (org_id, id), CONSTRAINT child_slug_fkey FOREIGN KEY (org_id, slug) REFERENCES probe.t (org_id, slug) ON DELETE CASCADE);
SELECT kernel.wall('probe.child');
CREATE INDEX child_org_id_slug_idx ON probe.child (org_id, slug);
