SET LOCAL lock_timeout = 0;

ALTER TABLE probe.things ADD COLUMN extra text;
