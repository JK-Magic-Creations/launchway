CREATE TABLE probe.kinds (org_id uuid NOT NULL, id uuid NOT NULL, x uuid NOT NULL, CONSTRAINT kinds_pkey PRIMARY KEY (org_id, id));
SELECT kernel.wall('probe.kinds');
CREATE UNIQUE INDEX kinds_x ON probe.kinds (id, x);
CREATE TABLE probe.child (org_id uuid NOT NULL, id uuid NOT NULL, pid uuid, kx uuid, CONSTRAINT child_pkey PRIMARY KEY (org_id, id), CONSTRAINT child_pid_fkey FOREIGN KEY (org_id, pid) REFERENCES probe.t (org_id, id) ON DELETE SET NULL (pid), CONSTRAINT child_k_fkey FOREIGN KEY (pid, kx) REFERENCES probe.kinds (id, x) MATCH FULL);
SELECT kernel.wall('probe.child');
