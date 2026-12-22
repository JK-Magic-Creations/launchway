-- Where the making of a repository on disk stands, for as long as it is not made: a row is written with the repository and removed
-- when the disk job has made it, so the table stays near empty and a repository with no row is there. A job that failed for good
-- leaves the row as failed, with the reason in words that name nothing of the server.
CREATE TABLE git.repository_storage (
    org_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    state text NOT NULL,
    reason text NOT NULL DEFAULT '',
    since timestamptz NOT NULL,
    CONSTRAINT repository_storage_pkey PRIMARY KEY (org_id, repository_id),
    CONSTRAINT repository_storage_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT repository_storage_state_check CHECK (state IN ('preparing', 'failed')),
    CONSTRAINT repository_storage_reason_check CHECK (length(reason) <= 200)
);

SELECT kernel.wall('git.repository_storage');

COMMENT ON TABLE git.repository_storage IS 'class=operational; about=the repositories the platform''s Git server has not made on disk yet, removed when it has';
COMMENT ON COLUMN git.repository_storage.org_id IS 'class=operational';
COMMENT ON COLUMN git.repository_storage.repository_id IS 'class=operational';
COMMENT ON COLUMN git.repository_storage.state IS 'class=operational; note=preparing or failed';
COMMENT ON COLUMN git.repository_storage.reason IS 'class=operational; note=why the making failed, in one of a few fixed sentences';
COMMENT ON COLUMN git.repository_storage.since IS 'class=operational; note=when the making was last asked for, or failed';
