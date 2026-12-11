CREATE TABLE probe.half_done (id uuid NOT NULL, CONSTRAINT half_done_pkey PRIMARY KEY (id));
SELECT 1 / 0;
