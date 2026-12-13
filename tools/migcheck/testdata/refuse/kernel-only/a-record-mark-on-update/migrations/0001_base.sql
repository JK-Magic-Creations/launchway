CREATE TABLE kernel.record_entries (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    topic text NOT NULL,
    CONSTRAINT record_entries_pkey PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('kernel.record_entries');
