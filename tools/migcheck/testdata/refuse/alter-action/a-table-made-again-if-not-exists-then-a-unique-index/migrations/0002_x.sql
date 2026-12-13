CREATE TABLE IF NOT EXISTS probe.t (org_id uuid NOT NULL, id uuid NOT NULL, CONSTRAINT t_pkey PRIMARY KEY (org_id, id));
CREATE UNIQUE INDEX t_note_key ON probe.t (org_id, note);
