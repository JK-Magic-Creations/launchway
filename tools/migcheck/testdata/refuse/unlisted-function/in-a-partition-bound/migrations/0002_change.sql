CREATE TABLE probe.events (org_id uuid NOT NULL, id uuid NOT NULL, at timestamptz NOT NULL, CONSTRAINT events_pkey PRIMARY KEY (org_id, id, at)) PARTITION BY RANGE (at);

CREATE TABLE probe.events_a PARTITION OF probe.events FOR VALUES FROM (md5('x')::timestamptz) TO ('2027-01-01');
