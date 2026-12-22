-- Comments on a pull request (docs/architecture/git/review.md, GIT-28). A thread is about the whole pull request, a file or lines of one, at
-- the commit it was started at, which never changes. Beside it is where those lines are now (seen_*), which a job writes after a push: at
-- another line, or nowhere (is_outdated). What people write is sealed, and so are the lines a thread is about, so that a comment on code
-- that is gone still shows it.
CREATE TABLE git.pull_threads (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    seq integer NOT NULL,
    revision integer NOT NULL,
    commit_id text NOT NULL,
    path text NOT NULL,
    side text NOT NULL,
    start_line integer NOT NULL,
    line integer NOT NULL,
    lines_sealed bytea,
    seen_commit text NOT NULL,
    seen_start_line integer NOT NULL,
    seen_line integer NOT NULL,
    is_outdated boolean NOT NULL DEFAULT false,
    comment_count integer NOT NULL,
    resolved_at timestamptz,
    resolved_by uuid,
    created_at timestamptz NOT NULL,
    CONSTRAINT pull_threads_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_threads_seq_key UNIQUE (org_id, pull_request_id, seq),
    CONSTRAINT pull_threads_pull_request_fkey FOREIGN KEY (org_id, pull_request_id) REFERENCES git.pull_requests (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_threads_count_check CHECK (seq >= 1 AND revision >= 1 AND comment_count >= 1),
    CONSTRAINT pull_threads_commit_check CHECK (length(commit_id) BETWEEN 40 AND 64 AND length(seen_commit) BETWEEN 40 AND 64),
    CONSTRAINT pull_threads_side_check CHECK (side IN ('new', 'old')),
    CONSTRAINT pull_threads_path_check CHECK (octet_length(path) <= 4096),
    CONSTRAINT pull_threads_lines_check CHECK (start_line BETWEEN 0 AND line AND (line = 0) = (start_line = 0) AND (path <> '' OR line = 0)),
    CONSTRAINT pull_threads_seen_lines_check CHECK (seen_start_line BETWEEN 0 AND seen_line AND (line = 0) = (seen_line = 0)),
    CONSTRAINT pull_threads_lines_sealed_check CHECK (octet_length(lines_sealed) >= 62 AND get_byte(lines_sealed, 0) = 1),
    CONSTRAINT pull_threads_resolved_check CHECK ((resolved_at IS NULL) = (resolved_by IS NULL))
);

CREATE INDEX pull_threads_org_id_repository_id_idx ON git.pull_threads (org_id, repository_id);

CREATE TABLE git.pull_comments (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    thread_id uuid NOT NULL,
    review_id uuid,
    seq integer NOT NULL,
    body_sealed bytea,
    actor_kind text NOT NULL,
    actor uuid NOT NULL,
    on_behalf_of uuid,
    created_at timestamptz NOT NULL,
    edited_at timestamptz,
    deleted_at timestamptz,
    CONSTRAINT pull_comments_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_comments_seq_key UNIQUE (org_id, thread_id, seq),
    CONSTRAINT pull_comments_thread_fkey FOREIGN KEY (org_id, thread_id) REFERENCES git.pull_threads (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_comments_seq_check CHECK (seq >= 1),
    CONSTRAINT pull_comments_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'agent')),
    CONSTRAINT pull_comments_body_sealed_check CHECK (octet_length(body_sealed) >= 62 AND get_byte(body_sealed, 0) = 1),
    CONSTRAINT pull_comments_deleted_check CHECK ((deleted_at IS NULL) = (body_sealed IS NOT NULL))
);

CREATE INDEX pull_comments_org_id_repository_id_idx ON git.pull_comments (org_id, repository_id);

SELECT kernel.wall('git.pull_threads');
SELECT kernel.wall('git.pull_comments');

COMMENT ON TABLE git.pull_threads IS 'class=secret; about=the threads of comments of a pull request: what each is about, and whether it is resolved';
COMMENT ON COLUMN git.pull_threads.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.id IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.seq IS 'class=operational; note=the number of the thread in its pull request';
COMMENT ON COLUMN git.pull_threads.revision IS 'class=operational; note=the revision the thread was started at';
COMMENT ON COLUMN git.pull_threads.commit_id IS 'class=operational; note=the commit whose file the lines are numbered in';
COMMENT ON COLUMN git.pull_threads.path IS 'class=operational; note=the path of a file, as in the Git tree, empty for a thread about the whole pull request';
COMMENT ON COLUMN git.pull_threads.side IS 'class=operational; note=the file as the source branch has it or as it was at the merge base';
COMMENT ON COLUMN git.pull_threads.start_line IS 'class=operational; note=zero for the whole file';
COMMENT ON COLUMN git.pull_threads.line IS 'class=operational; note=zero for the whole file';
COMMENT ON COLUMN git.pull_threads.lines_sealed IS 'class=secret; enc=sealed; purpose=the lines the thread is about, shown when the code has moved on; retention=row-lifetime; note=code of a repository';
COMMENT ON COLUMN git.pull_threads.seen_commit IS 'class=operational; note=the commit the thread was last found in';
COMMENT ON COLUMN git.pull_threads.seen_start_line IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.seen_line IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.is_outdated IS 'class=operational; note=the lines were changed or are gone';
COMMENT ON COLUMN git.pull_threads.comment_count IS 'class=operational; note=how many comments it was given, which numbers the next';
COMMENT ON COLUMN git.pull_threads.resolved_at IS 'class=operational';
COMMENT ON COLUMN git.pull_threads.resolved_by IS 'class=operational; note=the id of the principal that resolved it, never a name';
COMMENT ON COLUMN git.pull_threads.created_at IS 'class=operational';
COMMENT ON TABLE git.pull_comments IS 'class=secret; about=the comments of the threads of a pull request';
COMMENT ON COLUMN git.pull_comments.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.id IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.thread_id IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.review_id IS 'class=operational; note=the review it was sent with, if any';
COMMENT ON COLUMN git.pull_comments.seq IS 'class=operational; note=the number of the comment in its thread';
COMMENT ON COLUMN git.pull_comments.body_sealed IS 'class=secret; enc=sealed; purpose=what the commenter wrote; retention=row-lifetime; note=Markdown, removed when the comment is deleted';
COMMENT ON COLUMN git.pull_comments.actor_kind IS 'class=operational; note=the kind of actor that wrote it, so a comment of an agent is marked (GIT-30)';
COMMENT ON COLUMN git.pull_comments.actor IS 'class=operational; note=the id of the principal that wrote it, never a name';
COMMENT ON COLUMN git.pull_comments.on_behalf_of IS 'class=operational; note=the id of the person an agent acted for';
COMMENT ON COLUMN git.pull_comments.created_at IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.edited_at IS 'class=operational';
COMMENT ON COLUMN git.pull_comments.deleted_at IS 'class=operational';
