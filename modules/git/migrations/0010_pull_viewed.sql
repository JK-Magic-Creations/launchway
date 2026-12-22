-- The files of a pull request a person has viewed (docs/architecture/git/review.md). A mark holds which change to the file was viewed, so it
-- stops counting by itself when a push changes that file, and stays when a push leaves the file as it was. A path is
-- shorter than Git allows, so that it can be part of the key.
CREATE TABLE git.pull_viewed (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    person uuid NOT NULL,
    path text NOT NULL,
    change_id text NOT NULL,
    viewed_at timestamptz NOT NULL,
    CONSTRAINT pull_viewed_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_viewed_person_key UNIQUE (org_id, pull_request_id, person, path),
    CONSTRAINT pull_viewed_pull_request_fkey FOREIGN KEY (org_id, pull_request_id) REFERENCES git.pull_requests (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_viewed_path_check CHECK (octet_length(path) BETWEEN 1 AND 2000),
    CONSTRAINT pull_viewed_change_id_check CHECK (length(change_id) = 64)
);

CREATE INDEX pull_viewed_org_id_repository_id_idx ON git.pull_viewed (org_id, repository_id);

SELECT kernel.wall('git.pull_viewed');

COMMENT ON TABLE git.pull_viewed IS 'class=operational; about=which files of a pull request a person marked as viewed, and which change to each';
COMMENT ON COLUMN git.pull_viewed.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_viewed.id IS 'class=operational';
COMMENT ON COLUMN git.pull_viewed.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_viewed.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_viewed.person IS 'class=operational; note=the id of the person whose mark it is, never a name';
COMMENT ON COLUMN git.pull_viewed.path IS 'class=operational; note=the path of a file, as in the Git tree';
COMMENT ON COLUMN git.pull_viewed.change_id IS 'class=operational; note=the id of the change to the file that was viewed, the same as long as its two versions are';
COMMENT ON COLUMN git.pull_viewed.viewed_at IS 'class=operational';
