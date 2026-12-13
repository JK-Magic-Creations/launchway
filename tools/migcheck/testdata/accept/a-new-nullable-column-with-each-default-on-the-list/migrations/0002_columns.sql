ALTER TABLE probe.things ADD COLUMN small int2 DEFAULT -32768;

ALTER TABLE probe.things ADD COLUMN size int4 DEFAULT 2147483647;

ALTER TABLE probe.things ADD COLUMN big int8 DEFAULT 3000000000;

ALTER TABLE probe.things ADD COLUMN is_done bool DEFAULT false;

ALTER TABLE probe.things ADD COLUMN label text DEFAULT '';

ALTER TABLE probe.things ADD COLUMN title text DEFAULT 'untitled';

ALTER TABLE probe.things ADD COLUMN doc jsonb DEFAULT '{}';

ALTER TABLE probe.things ADD COLUMN items jsonb DEFAULT '[]';

ALTER TABLE probe.things ADD COLUMN seen_at timestamptz DEFAULT now();

ALTER TABLE probe.things ADD COLUMN made_at timestamptz DEFAULT transaction_timestamp();

ALTER TABLE probe.things ADD COLUMN read_at timestamptz DEFAULT CURRENT_TIMESTAMP;

ALTER TABLE probe.things ADD COLUMN plain int4;

ALTER TABLE probe.things ADD COLUMN later int4;

ALTER TABLE probe.things ALTER COLUMN later SET DEFAULT 7;
