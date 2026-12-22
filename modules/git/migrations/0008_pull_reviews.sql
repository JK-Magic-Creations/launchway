-- Reviews of pull requests, and who was asked for one (docs/architecture/git/review.md). A review points at the revision and the commit it was
-- made of, so a force push erases none (GIT-28). It is never changed but by its dismissal, and what people write is sealed.
CREATE TABLE git.pull_reviews (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    seq integer NOT NULL,
    revision integer NOT NULL,
    head text NOT NULL,
    verdict text NOT NULL,
    body_sealed bytea NOT NULL,
    actor_kind text NOT NULL,
    actor uuid NOT NULL,
    on_behalf_of uuid,
    created_at timestamptz NOT NULL,
    dismissed_at timestamptz,
    dismissed_by uuid,
    dismissed_reason_sealed bytea,
    CONSTRAINT pull_reviews_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_reviews_seq_key UNIQUE (org_id, pull_request_id, seq),
    CONSTRAINT pull_reviews_pull_request_fkey FOREIGN KEY (org_id, pull_request_id) REFERENCES git.pull_requests (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_reviews_seq_check CHECK (seq >= 1 AND revision >= 1),
    CONSTRAINT pull_reviews_head_check CHECK (length(head) BETWEEN 40 AND 64),
    CONSTRAINT pull_reviews_verdict_check CHECK (verdict IN ('approve', 'request_changes', 'comment')),
    CONSTRAINT pull_reviews_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'agent')),
    -- Only a person decides (GIT-30): the code says so in words, and the table holds it whatever the code does.
    CONSTRAINT pull_reviews_decider_check CHECK (verdict = 'comment' OR actor_kind = 'person'),
    CONSTRAINT pull_reviews_body_sealed_check CHECK (octet_length(body_sealed) >= 62 AND get_byte(body_sealed, 0) = 1),
    CONSTRAINT pull_reviews_dismissed_check CHECK ((dismissed_at IS NULL) = (dismissed_by IS NULL) AND (dismissed_at IS NULL) = (dismissed_reason_sealed IS NULL)),
    CONSTRAINT pull_reviews_dismissed_reason_sealed_check CHECK (octet_length(dismissed_reason_sealed) >= 62 AND get_byte(dismissed_reason_sealed, 0) = 1)
);

-- The purge of a repository deletes its reviews a batch at a time by repository.
CREATE INDEX pull_reviews_org_id_repository_id_idx ON git.pull_reviews (org_id, repository_id);

-- Who was asked for a review and has not given one since: a review takes the row away.
CREATE TABLE git.pull_reviewers (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    reviewer uuid NOT NULL,
    asked_by uuid NOT NULL,
    asked_at timestamptz NOT NULL,
    CONSTRAINT pull_reviewers_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_reviewers_reviewer_key UNIQUE (org_id, pull_request_id, reviewer),
    CONSTRAINT pull_reviewers_pull_request_fkey FOREIGN KEY (org_id, pull_request_id) REFERENCES git.pull_requests (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE
);

-- What a rule of refs asks of an approval of a pull request into a branch it covers. The columns are empty for the rules there are, and for
-- one the build that runs while this file does makes: such a rule asks nothing of an approval.
ALTER TABLE git.ref_rules ADD COLUMN approvals_fresh_only boolean;
ALTER TABLE git.ref_rules ADD COLUMN approvals_not_by_author boolean;
ALTER TABLE git.ref_rules ADD COLUMN approvals_not_by_pusher boolean;

COMMENT ON COLUMN git.ref_rules.approvals_fresh_only IS 'class=operational; note=an approval counts only for the commit it was given for, empty is no';
COMMENT ON COLUMN git.ref_rules.approvals_not_by_author IS 'class=operational; note=the approval of the one who opened the pull request does not count, empty is no';
COMMENT ON COLUMN git.ref_rules.approvals_not_by_pusher IS 'class=operational; note=the approval of the one who pushed the head does not count, empty is no';

SELECT kernel.wall('git.pull_reviews');
SELECT kernel.wall('git.pull_reviewers');

COMMENT ON TABLE git.pull_reviews IS 'class=secret; about=the reviews of a pull request: what a reviewer said of one commit of it';
COMMENT ON COLUMN git.pull_reviews.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviews.id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviews.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviews.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviews.seq IS 'class=operational; note=the number of the review in its pull request, which orders what a reviewer said';
COMMENT ON COLUMN git.pull_reviews.revision IS 'class=operational; note=the revision that was reviewed';
COMMENT ON COLUMN git.pull_reviews.head IS 'class=operational; note=the commit that was reviewed, an approval is bound to it';
COMMENT ON COLUMN git.pull_reviews.verdict IS 'class=operational';
COMMENT ON COLUMN git.pull_reviews.body_sealed IS 'class=secret; enc=sealed; purpose=what the reviewer wrote; retention=row-lifetime; note=Markdown, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN git.pull_reviews.actor_kind IS 'class=operational; note=the kind of actor that gave it, so a review of an agent is marked (GIT-30)';
COMMENT ON COLUMN git.pull_reviews.actor IS 'class=operational; note=the id of the principal that gave it, never a name';
COMMENT ON COLUMN git.pull_reviews.on_behalf_of IS 'class=operational; note=the id of the person an agent acted for';
COMMENT ON COLUMN git.pull_reviews.created_at IS 'class=operational';
COMMENT ON COLUMN git.pull_reviews.dismissed_at IS 'class=operational; note=when it was dismissed, a dismissed review counts for nothing';
COMMENT ON COLUMN git.pull_reviews.dismissed_by IS 'class=operational; note=the id of the principal that dismissed it, never a name';
COMMENT ON COLUMN git.pull_reviews.dismissed_reason_sealed IS 'class=secret; enc=sealed; purpose=why the review was dismissed; retention=row-lifetime; note=a person wrote it';
COMMENT ON TABLE git.pull_reviewers IS 'class=operational; about=who was asked to review a pull request and has not done so since';
COMMENT ON COLUMN git.pull_reviewers.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviewers.id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviewers.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_reviewers.reviewer IS 'class=operational; note=the member id of the one who was asked, never a name';
COMMENT ON COLUMN git.pull_reviewers.asked_by IS 'class=operational; note=the id of the principal that asked, never a name';
COMMENT ON COLUMN git.pull_reviewers.asked_at IS 'class=operational';
