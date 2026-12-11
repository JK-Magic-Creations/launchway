ALTER TABLE probe.things ADD COLUMN token text DEFAULT gen_random_uuid()::text;
