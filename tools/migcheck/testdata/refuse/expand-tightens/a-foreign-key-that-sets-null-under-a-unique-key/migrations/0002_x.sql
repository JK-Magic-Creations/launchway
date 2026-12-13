CREATE TABLE probe.child (org_id uuid NOT NULL, id uuid NOT NULL, pid uuid, CONSTRAINT child_pkey PRIMARY KEY (org_id, id), CONSTRAINT child_pid_fkey FOREIGN KEY (org_id, pid) REFERENCES probe.t (org_id, id) ON DELETE SET NULL (pid), CONSTRAINT child_pid_key UNIQUE NULLS NOT DISTINCT (org_id, pid));
SELECT kernel.wall('probe.child');
