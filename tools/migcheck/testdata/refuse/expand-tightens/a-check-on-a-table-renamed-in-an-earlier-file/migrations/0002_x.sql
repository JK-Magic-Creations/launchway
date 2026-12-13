CREATE TABLE probe.a (org_id uuid NOT NULL, id uuid NOT NULL, note text, CONSTRAINT a_pkey PRIMARY KEY (org_id, id));
SELECT kernel.wall('probe.a');
ALTER TABLE probe.a RENAME TO b;
