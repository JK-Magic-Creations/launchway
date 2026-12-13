ALTER TABLE probe.things ADD COLUMN size integer DEFAULT 0;

ALTER TABLE probe.things ADD COLUMN seen_at timestamptz DEFAULT now();

ALTER TABLE probe.things ADD COLUMN token text;
