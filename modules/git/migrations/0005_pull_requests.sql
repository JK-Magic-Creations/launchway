-- Pull requests (docs/architecture/git/review.md): the proposed changes to a repository, and the revisions each push makes of one.
-- A title is a label for people to read, like a repository's name, and is kept in the clear so a list can be found by it; the
-- description is what a customer wrote and is sealed. A number is the repository's own, counted in git.pull_counters.

-- A repository's purge erases its pull requests a batch at a time, each batch in a unit of its own, and the repository stands in the trash with
-- the time its purge began meanwhile: it cannot be restored, purged again or listed while it is half erased.
-- This is the first statement because it takes the strongest lock of git.repositories (ACCESS EXCLUSIVE). The foreign keys below take a weaker
-- one of the same table (SHARE ROW EXCLUSIVE), and a unit that took that first and this one later could wait in a circle with a request that
-- reads the table and then writes it. The migrator tries again after a lock timeout, not after a deadlock.
ALTER TABLE git.repositories ADD COLUMN purging_at timestamptz;

-- The next number of each repository's pull requests; the counter is read and moved in the unit that opens the pull request.
CREATE TABLE git.pull_counters (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    next_number integer NOT NULL DEFAULT 1,
    CONSTRAINT pull_counters_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_counters_repository_key UNIQUE (org_id, repository_id),
    CONSTRAINT pull_counters_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_counters_next_number_check CHECK (next_number >= 1)
);

CREATE TABLE git.pull_requests (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    number integer NOT NULL,
    state text NOT NULL DEFAULT 'open',
    is_draft boolean NOT NULL DEFAULT false,
    title text NOT NULL,
    body_sealed bytea NOT NULL,
    source_branch text NOT NULL,
    target_branch text NOT NULL,
    head text NOT NULL,
    base text NOT NULL,
    merge_base text NOT NULL DEFAULT '',
    merge_commit text NOT NULL DEFAULT '',
    merge_method text NOT NULL DEFAULT '',
    merged_by uuid,
    closed_by uuid,
    author_actor_kind text NOT NULL,
    author_principal uuid NOT NULL,
    author_on_behalf_of uuid,
    reverts_number integer NOT NULL DEFAULT 0,
    revision_count integer NOT NULL DEFAULT 1,
    source_push_order bigint NOT NULL DEFAULT 0,
    target_push_order bigint NOT NULL DEFAULT 0,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    merged_at timestamptz,
    closed_at timestamptz,
    CONSTRAINT pull_requests_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_requests_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_requests_number_check CHECK (number >= 1),
    CONSTRAINT pull_requests_state_check CHECK (state IN ('open', 'queued', 'merged', 'closed')),
    CONSTRAINT pull_requests_draft_check CHECK (NOT is_draft OR state IN ('open', 'closed')),
    CONSTRAINT pull_requests_title_check CHECK (length(title) BETWEEN 1 AND 256),
    CONSTRAINT pull_requests_body_sealed_check CHECK (octet_length(body_sealed) >= 62 AND get_byte(body_sealed, 0) = 1),
    CONSTRAINT pull_requests_branches_check CHECK (length(source_branch) BETWEEN 1 AND 255 AND length(target_branch) BETWEEN 1 AND 255),
    CONSTRAINT pull_requests_commits_check CHECK (length(head) BETWEEN 40 AND 64 AND length(base) BETWEEN 40 AND 64),
    CONSTRAINT pull_requests_merge_method_check CHECK (merge_method IN ('', 'merge', 'squash', 'rebase', 'fast_forward')),
    CONSTRAINT pull_requests_author_actor_kind_check CHECK (author_actor_kind IN ('person', 'service', 'station', 'agent', 'operator', 'vendor', 'role', 'deploy_key', 'item')),
    CONSTRAINT pull_requests_reverts_check CHECK (reverts_number >= 0),
    CONSTRAINT pull_requests_revision_count_check CHECK (revision_count >= 1),
    CONSTRAINT pull_requests_push_order_check CHECK (source_push_order >= 0 AND target_push_order >= 0),
    CONSTRAINT pull_requests_merged_check CHECK ((state = 'merged') = (merged_at IS NOT NULL))
);

-- A number is unique in its repository.
CREATE UNIQUE INDEX pull_requests_org_id_repository_id_number_key ON git.pull_requests (org_id, repository_id, number);
-- The list of a repository reads by state, by author, by source branch or by target branch, newest first, and by each of the three with a
-- state: each of these eight lists has an index that ends in the number (and the unique index of the number serves the list with none), so a
-- page of a list reads the rows of the page and one more. Any other combination of narrowings is refused by the list.
CREATE INDEX pull_requests_org_id_repository_id_state_number_idx ON git.pull_requests (org_id, repository_id, state, number DESC);
CREATE INDEX pull_requests_org_id_repository_id_author_number_idx ON git.pull_requests (org_id, repository_id, author_principal, number DESC);
CREATE INDEX pull_requests_org_id_repository_id_source_number_idx ON git.pull_requests (org_id, repository_id, source_branch, number DESC);
CREATE INDEX pull_requests_org_id_repository_id_target_number_idx ON git.pull_requests (org_id, repository_id, target_branch, number DESC);
CREATE INDEX pull_requests_org_id_repository_id_author_state_number_idx ON git.pull_requests (org_id, repository_id, author_principal, state, number DESC);
CREATE INDEX pull_requests_org_id_repository_id_source_state_number_idx ON git.pull_requests (org_id, repository_id, source_branch, state, number DESC);
CREATE INDEX pull_requests_org_id_repository_id_target_state_number_idx ON git.pull_requests (org_id, repository_id, target_branch, state, number DESC);
-- A push finds the open pull requests that name its branch as source or as target.
CREATE INDEX pull_requests_org_id_repository_id_source_idx ON git.pull_requests (org_id, repository_id, source_branch) WHERE state IN ('open', 'queued');
CREATE INDEX pull_requests_org_id_repository_id_target_idx ON git.pull_requests (org_id, repository_id, target_branch) WHERE state IN ('open', 'queued');
-- One live pull request between two branches of a repository (GIT-21): a second open, or the reopening of an older one, is refused by the table.
CREATE UNIQUE INDEX pull_requests_live_between_key ON git.pull_requests (org_id, repository_id, source_branch, target_branch) WHERE state IN ('open', 'queued');

-- The head and base at each update of a pull request: a force push adds one and erases none (GIT-28).
CREATE TABLE git.pull_revisions (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    seq integer NOT NULL,
    head text NOT NULL,
    base text NOT NULL,
    is_forced boolean NOT NULL DEFAULT false,
    is_pending boolean NOT NULL DEFAULT false,
    is_unknown boolean NOT NULL DEFAULT false,
    is_unread boolean NOT NULL DEFAULT false,
    unread_reason text NOT NULL DEFAULT '',
    pushed_side text NOT NULL DEFAULT '',
    settle_attempts integer NOT NULL DEFAULT 0,
    settle_deferrals integer NOT NULL DEFAULT 0,
    settle_retry_at timestamptz,
    settle_claimed_at timestamptz,
    settle_deferred_at timestamptz,
    actor_kind text NOT NULL,
    actor uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pull_revisions_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_revisions_seq_key UNIQUE (org_id, pull_request_id, seq),
    CONSTRAINT pull_revisions_pull_request_fkey FOREIGN KEY (org_id, pull_request_id) REFERENCES git.pull_requests (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_revisions_seq_check CHECK (seq >= 1),
    CONSTRAINT pull_revisions_pushed_side_check CHECK (pushed_side IN ('', 'source', 'target')),
    CONSTRAINT pull_revisions_pending_check CHECK (NOT is_pending OR (pushed_side <> '' AND NOT is_forced AND NOT is_unknown AND NOT is_unread)),
    CONSTRAINT pull_revisions_unknown_check CHECK (NOT (is_forced AND is_unknown)),
    CONSTRAINT pull_revisions_unread_check CHECK ((NOT is_unread OR (NOT is_forced AND NOT is_unknown AND unread_reason <> '')) AND (is_unread OR unread_reason = '')),
    CONSTRAINT pull_revisions_attempts_check CHECK (settle_attempts >= 0 AND settle_deferrals >= 0),
    CONSTRAINT pull_revisions_commits_check CHECK (length(head) BETWEEN 40 AND 64 AND length(base) BETWEEN 40 AND 64),
    CONSTRAINT pull_revisions_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key', 'item'))
);

-- The purge of a repository deletes its revisions a batch at a time by repository.
CREATE INDEX pull_revisions_org_id_repository_id_idx ON git.pull_revisions (org_id, repository_id);

-- The job that settles revisions takes the ones tried least first, oldest first, a repository at a time: the index is in that order, so a page
-- is the first rows of the index and not a sort of everything pending, and it holds the two times the claim and the next-run question look at.
CREATE INDEX pull_revisions_pending_idx ON git.pull_revisions (org_id, repository_id, settle_attempts, created_at, id) INCLUDE (settle_retry_at, settle_claimed_at) WHERE is_pending;

SELECT kernel.wall('git.pull_counters');
SELECT kernel.wall('git.pull_requests');
SELECT kernel.wall('git.pull_revisions');

COMMENT ON TABLE git.pull_counters IS 'class=operational; about=the next pull request number of each repository';
COMMENT ON COLUMN git.pull_counters.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_counters.id IS 'class=operational';
COMMENT ON COLUMN git.pull_counters.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_counters.next_number IS 'class=operational';

COMMENT ON TABLE git.pull_requests IS 'class=secret; about=the pull requests of a repository: a proposed change from one branch to another, and where it stands';
COMMENT ON COLUMN git.pull_requests.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.id IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.number IS 'class=operational; note=the number in the repository, which people name a pull request by';
COMMENT ON COLUMN git.pull_requests.state IS 'class=operational; note=open, queued, merged or closed, a draft is a mark on an open one';
COMMENT ON COLUMN git.pull_requests.is_draft IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.title IS 'class=operational; note=a label for people to read, as a repository name is, kept in the clear so a list can be found by it, no secret';
COMMENT ON COLUMN git.pull_requests.body_sealed IS 'class=secret; enc=sealed; purpose=the description the author wrote; retention=row-lifetime; note=a customer wrote it, so it is held as the strictest class a module may seal into, Markdown, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN git.pull_requests.source_branch IS 'class=operational; note=a branch name, as in the Git ref';
COMMENT ON COLUMN git.pull_requests.target_branch IS 'class=operational; note=a branch name, as in the Git ref';
COMMENT ON COLUMN git.pull_requests.head IS 'class=operational; note=the commit at the tip of the source branch at the latest revision';
COMMENT ON COLUMN git.pull_requests.base IS 'class=operational; note=the commit at the tip of the target branch at the latest revision';
COMMENT ON COLUMN git.pull_requests.merge_base IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.merge_commit IS 'class=operational; note=the commit a merge made, empty until merged';
COMMENT ON COLUMN git.pull_requests.merge_method IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.merged_by IS 'class=operational; note=the id of the principal that merged, never a name';
COMMENT ON COLUMN git.pull_requests.closed_by IS 'class=operational; note=the id of the principal that closed, never a name';
COMMENT ON COLUMN git.pull_requests.author_actor_kind IS 'class=operational; note=the kind of actor that opened it, so a pull request an agent wrote is marked (GIT-30)';
COMMENT ON COLUMN git.pull_requests.author_principal IS 'class=operational; note=the id of the principal that opened it, never a name';
COMMENT ON COLUMN git.pull_requests.author_on_behalf_of IS 'class=operational; note=the id of the person an agent acted for, whose approval then does not count';
COMMENT ON COLUMN git.pull_requests.reverts_number IS 'class=operational; note=the number of the pull request this one reverts, 0 for none';
COMMENT ON COLUMN git.pull_requests.revision_count IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.source_push_order IS 'class=operational; note=the number of the last push that named the source branch and that the pull request has followed, or the last number issued when it was made or reopened, so a push with a smaller or equal number is ignored';
COMMENT ON COLUMN git.pull_requests.target_push_order IS 'class=operational; note=the same for the target branch';
COMMENT ON COLUMN git.pull_requests.version IS 'class=operational; note=counts the changes, for the etag';
COMMENT ON COLUMN git.pull_requests.created_at IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.updated_at IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.merged_at IS 'class=operational';
COMMENT ON COLUMN git.pull_requests.closed_at IS 'class=operational';

COMMENT ON TABLE git.pull_revisions IS 'class=operational; about=the head and base of a pull request at each push, kept when a branch is force pushed';
COMMENT ON COLUMN git.pull_revisions.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.id IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.seq IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.head IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.base IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.is_forced IS 'class=operational; note=the new head did not contain the old one, only true once it was read and never guessed';
COMMENT ON COLUMN git.pull_revisions.is_pending IS 'class=operational; note=the push is recorded, whether it rewrote history and the merge base are not yet read from the repository, a job does that';
COMMENT ON COLUMN git.pull_revisions.pushed_side IS 'class=operational; note=which branch of the pull request the push moved, source or target, while the facts are pending';
COMMENT ON COLUMN git.pull_revisions.is_unknown IS 'class=operational; note=the job found that the commits of the revision are no longer in the repository (a later push replaced them), so whether it rewrote history can never be read, and it is not marked as rewritten';
COMMENT ON COLUMN git.pull_revisions.is_unread IS 'class=operational; note=the revision was tried as many times as a revision is and its own read could not be made (too large, or longer than a read may take): it is no longer pending, and a reopening or the next push to the pull request gives it a fresh attempt';
COMMENT ON COLUMN git.pull_revisions.unread_reason IS 'class=operational; note=why an unread revision could not be read, a short word (too_large, too_slow, git_failed or unavailable), empty while it is not unread';
COMMENT ON COLUMN git.pull_revisions.settle_attempts IS 'class=operational; note=how many times the read of the revision failed for a cause that is the revision own (an answer too large, a read that took longer than a read may): the only cause that counts toward the cap, never a role that was not ready or busy, a transport error or a run that ran out of its time';
COMMENT ON COLUMN git.pull_revisions.settle_deferrals IS 'class=operational; note=how many times the read was put off for a cause that is not the revision own, which makes the wait before the next try grow';
COMMENT ON COLUMN git.pull_revisions.settle_retry_at IS 'class=operational; note=no job takes the revision before this time (the wait after a read that was put off or that failed)';
COMMENT ON COLUMN git.pull_revisions.settle_claimed_at IS 'class=operational; note=when a job took the revision to read its facts, which is also the name of that claim: only the job that holds it releases or settles the revision, and another job leaves it alone until a lease has passed';
COMMENT ON COLUMN git.pull_revisions.settle_deferred_at IS 'class=operational; note=when the read of the revision was first put off for a cause that is not its own, which a day later ends the waiting: the revision is then unread, with the reason unavailable';
COMMENT ON COLUMN git.pull_revisions.actor_kind IS 'class=operational';
COMMENT ON COLUMN git.pull_revisions.actor IS 'class=operational; note=the id of the principal that pushed, never a name';
COMMENT ON COLUMN git.pull_revisions.created_at IS 'class=operational';
COMMENT ON COLUMN git.repositories.purging_at IS 'class=operational; note=when the purge of a repository of the trash began, which is erased a batch at a time and removed after the last';
