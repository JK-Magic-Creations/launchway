-- Who pushed each branch last, and what they left it at (docs/architecture/git/review.md): a pull request may be opened by somebody else, and an
-- approval of the one who pushed is not one of somebody who only read.
CREATE TABLE git.branch_pushes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    branch text NOT NULL,
    commit text NOT NULL,
    actor_kind text NOT NULL,
    actor uuid NOT NULL,
    pushed_at timestamptz NOT NULL,
    CONSTRAINT branch_pushes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT branch_pushes_branch_key UNIQUE (org_id, repository_id, branch),
    CONSTRAINT branch_pushes_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT branch_pushes_branch_check CHECK (octet_length(branch) BETWEEN 1 AND 1024),
    CONSTRAINT branch_pushes_commit_check CHECK (length(commit) IN (40, 64)),
    CONSTRAINT branch_pushes_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key', 'item'))
);

SELECT kernel.wall('git.branch_pushes');

COMMENT ON TABLE git.branch_pushes IS 'class=operational; about=who pushed each branch last, which an approval of a pull request is held against';
COMMENT ON COLUMN git.branch_pushes.org_id IS 'class=operational';
COMMENT ON COLUMN git.branch_pushes.id IS 'class=operational';
COMMENT ON COLUMN git.branch_pushes.repository_id IS 'class=operational';
COMMENT ON COLUMN git.branch_pushes.branch IS 'class=operational; note=a branch name, as in the Git ref';
COMMENT ON COLUMN git.branch_pushes.commit IS 'class=operational; note=the commit the push left the branch at, a row says nothing of any other';
COMMENT ON COLUMN git.branch_pushes.actor_kind IS 'class=operational';
COMMENT ON COLUMN git.branch_pushes.actor IS 'class=operational; note=the id of the principal that pushed, never a name';
COMMENT ON COLUMN git.branch_pushes.pushed_at IS 'class=operational';
