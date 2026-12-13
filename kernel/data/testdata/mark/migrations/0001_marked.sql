-- Tables behind the wall for the tests of the mark of a write: a plain one, one whose rows a delete of the first cascades to, and
-- a partitioned one with one partition, each walled.
CREATE TABLE probe.notes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    CONSTRAINT notes_pkey PRIMARY KEY (org_id, id)
);
CREATE TABLE probe.tags (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    note_id uuid NOT NULL,
    CONSTRAINT tags_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT tags_note_id_fkey FOREIGN KEY (org_id, note_id) REFERENCES probe.notes (org_id, id) ON DELETE CASCADE
);
CREATE INDEX tags_note_id_idx ON probe.tags (org_id, note_id);
CREATE TABLE probe.events (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    at timestamptz NOT NULL,
    CONSTRAINT events_pkey PRIMARY KEY (org_id, id, at)
) PARTITION BY RANGE (at);
CREATE TABLE probe.events_2026 PARTITION OF probe.events FOR VALUES FROM ('2026-01-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
SELECT kernel.wall('probe.notes');
SELECT kernel.wall('probe.tags');
SELECT kernel.wall('probe.events');
SELECT kernel.wall('probe.events_2026');
