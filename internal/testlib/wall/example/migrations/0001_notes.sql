-- The example module's one table: notes of an Organization. It follows every convention: org_id first, the key is
-- (org_id, id), and the table is walled in the same file that makes it. There is no foreign key to the Organizations: a row
-- names its Organization by org_id and nothing more.
CREATE TABLE example.notes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT notes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT notes_body_check CHECK (length(body) BETWEEN 1 AND 1000)
);

SELECT kernel.wall('example.notes');
