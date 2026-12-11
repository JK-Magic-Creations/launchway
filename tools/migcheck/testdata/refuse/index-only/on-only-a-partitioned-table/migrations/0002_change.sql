CREATE TABLE probe.events (org_id uuid NOT NULL, id uuid NOT NULL, at timestamptz NOT NULL, CONSTRAINT events_pkey PRIMARY KEY (org_id, id, at)) PARTITION BY RANGE (at);

CREATE INDEX events_org_id_at_idx ON ONLY probe.events (org_id, at);
