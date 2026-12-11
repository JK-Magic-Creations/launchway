ALTER TABLE probe.things ADD COLUMN token text DEFAULT md5('x');
