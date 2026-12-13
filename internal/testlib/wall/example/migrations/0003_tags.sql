-- The tags of the example module's notes. A tag belongs to its note: deleting the note deletes its tags with it (the database
-- does it, by the foreign key), so the end of a unit of work sees rows of a table the module's code did not name. The table is
-- partitioned, so a row of it is written to one of its partitions and is a row of the table all the same.
CREATE TABLE example.tags (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    note_id uuid NOT NULL,
    tag text NOT NULL,
    CONSTRAINT tags_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT tags_note_fkey FOREIGN KEY (org_id, note_id) REFERENCES example.notes (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT tags_tag_check CHECK (length(tag) BETWEEN 1 AND 1000)
) PARTITION BY HASH (id);

CREATE TABLE example.tags_0 PARTITION OF example.tags FOR VALUES WITH (MODULUS 2, REMAINDER 0);
CREATE TABLE example.tags_1 PARTITION OF example.tags FOR VALUES WITH (MODULUS 2, REMAINDER 1);

CREATE INDEX tags_note_idx ON example.tags (org_id, note_id);

SELECT kernel.wall('example.tags');
SELECT kernel.wall('example.tags_0');
SELECT kernel.wall('example.tags_1');

COMMENT ON TABLE example.tags IS 'class=operational; about=the tags of the notes of the example module';
COMMENT ON COLUMN example.tags.org_id IS 'class=operational';
COMMENT ON COLUMN example.tags.id IS 'class=operational';
COMMENT ON COLUMN example.tags.note_id IS 'class=operational';
COMMENT ON COLUMN example.tags.tag IS 'class=operational; note=a made up word that a test writes';
