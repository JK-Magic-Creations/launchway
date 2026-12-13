CREATE TABLE IF NOT EXISTS probe.t (org_id uuid NOT NULL, id uuid NOT NULL, CONSTRAINT t_pkey PRIMARY KEY (org_id, id));
ALTER TABLE probe.t ADD CONSTRAINT t_note_check CHECK (note IS NOT NULL) NOT VALID;
