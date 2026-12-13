-- How many times each note was read: the example module's bookkeeping. A read bumps the count and records nothing, so the
-- module declares the table bookkeeping in its manifest; a change to a note itself is always recorded.
CREATE TABLE example.reads (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    reads bigint NOT NULL DEFAULT 1,
    CONSTRAINT reads_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT reads_reads_check CHECK (reads > 0)
);

SELECT kernel.wall('example.reads');

COMMENT ON TABLE example.reads IS 'class=operational; about=how many times each note of the example module was read';
COMMENT ON COLUMN example.reads.org_id IS 'class=operational';
COMMENT ON COLUMN example.reads.id IS 'class=operational; note=the id of the note that was read';
COMMENT ON COLUMN example.reads.reads IS 'class=operational';
