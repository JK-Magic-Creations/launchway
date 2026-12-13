CREATE TABLE probe.child (org_id uuid NOT NULL, id uuid NOT NULL, pid uuid, CONSTRAINT child_pkey PRIMARY KEY (org_id, id), CONSTRAINT child_pid_fkey FOREIGN KEY (org_id, pid) REFERENCES probe.t (org_id, id) ON DELETE CASCADE);
CREATE TABLE probe.grand (org_id uuid NOT NULL, id uuid NOT NULL, cid uuid, CONSTRAINT grand_pkey PRIMARY KEY (org_id, id), CONSTRAINT grand_cid_fkey FOREIGN KEY (org_id, cid) REFERENCES probe.child (org_id, id) ON DELETE SET NULL (cid));
CREATE UNIQUE INDEX grand_cid ON probe.grand (org_id, cid) NULLS NOT DISTINCT;
