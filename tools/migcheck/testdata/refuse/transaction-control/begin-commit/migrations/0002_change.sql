BEGIN;

ALTER TABLE probe.things ADD COLUMN extra text;

COMMIT;
