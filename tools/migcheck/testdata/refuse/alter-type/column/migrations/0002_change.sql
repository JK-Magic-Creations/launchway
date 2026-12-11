ALTER TABLE probe.things ALTER COLUMN note TYPE jsonb USING note::jsonb;
