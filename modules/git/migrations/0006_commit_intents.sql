-- The commits of files that were decided and not yet recorded. A commit made through the API is decided and written here in one unit, given
-- to Git with no transaction open, and recorded as a push in a second unit, which marks the row. When that second unit never runs (the
-- server stopped in between), a job queued with the row asks Git whether the branch holds the commit and records it for the one who made it.
-- The job removes the row in the end, and not the unit before it: the same request sent twice makes one commit and two rows, and the second
-- must find that the move is recorded. So a row lives for minutes and the table stays near empty. It holds names of refs, ids of
-- commits and who asked: no text of a file, no path and no message.
CREATE TABLE git.commit_intents (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    branch text NOT NULL,
    old_commit text NOT NULL,
    new_commit text NOT NULL,
    way text NOT NULL,
    actor_kind text NOT NULL,
    actor uuid NOT NULL,
    bypassed jsonb NOT NULL,
    is_pull_asked boolean NOT NULL,
    created_at timestamptz NOT NULL,
    recorded_at timestamptz,
    CONSTRAINT commit_intents_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT commit_intents_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT commit_intents_branch_check CHECK (octet_length(branch) BETWEEN 1 AND 255),
    CONSTRAINT commit_intents_commits_check CHECK (length(old_commit) IN (40, 64) AND length(new_commit) IN (40, 64)),
    CONSTRAINT commit_intents_way_check CHECK (length(way) BETWEEN 1 AND 16),
    CONSTRAINT commit_intents_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key', 'item'))
);

CREATE INDEX commit_intents_org_id_repository_id_idx ON git.commit_intents (org_id, repository_id, new_commit);

SELECT kernel.wall('git.commit_intents');

COMMENT ON TABLE git.commit_intents IS 'class=operational; about=the commits made through the API that Git was asked for and that are not recorded yet, removed within minutes';
COMMENT ON COLUMN git.commit_intents.org_id IS 'class=operational';
COMMENT ON COLUMN git.commit_intents.id IS 'class=operational; note=the id of the push the commit is recorded as';
COMMENT ON COLUMN git.commit_intents.repository_id IS 'class=operational';
COMMENT ON COLUMN git.commit_intents.branch IS 'class=operational; note=the branch the commit goes to, without refs/heads/';
COMMENT ON COLUMN git.commit_intents.old_commit IS 'class=operational; note=where the branch was, zeros for a new branch';
COMMENT ON COLUMN git.commit_intents.new_commit IS 'class=operational';
COMMENT ON COLUMN git.commit_intents.way IS 'class=operational; note=how the request came in: session, token or mcp';
COMMENT ON COLUMN git.commit_intents.actor_kind IS 'class=operational';
COMMENT ON COLUMN git.commit_intents.actor IS 'class=operational; note=the id of the principal that made the commit, never a name';
COMMENT ON COLUMN git.commit_intents.bypassed IS 'class=operational; note=the rules of the refs the principal bypassed, by id, kind, pattern and the reason they may';
COMMENT ON COLUMN git.commit_intents.is_pull_asked IS 'class=operational; note=a pull request was asked for with the commit';
COMMENT ON COLUMN git.commit_intents.created_at IS 'class=operational';
COMMENT ON COLUMN git.commit_intents.recorded_at IS 'class=operational; note=when the commit was recorded, empty until then';
