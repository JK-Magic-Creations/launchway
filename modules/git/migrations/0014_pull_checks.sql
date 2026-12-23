-- The results of the runs of a pull request (docs/architecture/git/review.md), and which of them a rule asks for before a merge.

-- Empty asks for none, which is what the rules there are ask, and what one the build that runs while this file does makes asks.
ALTER TABLE git.ref_rules ADD COLUMN required_checks text[];

COMMENT ON COLUMN git.ref_rules.required_checks IS 'class=operational; note=the checks that must have passed for the commit that is merged, each a pipeline or a pipeline and a step with a slash between, empty for none';

-- A change is merged with its target to be tested when it is made and when somebody asks for it again.
ALTER TABLE git.pull_requests ADD COLUMN test_count bigint;

COMMENT ON COLUMN git.pull_requests.test_count IS 'class=operational; note=how many times the change was merged with its target to be tested, which orders its runs, empty for none';

-- The last word of each check on a pull request. Its commit is one the pull request was at: a check counts only while it is at it.
CREATE TABLE git.pull_checks (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    pull_request_id uuid NOT NULL,
    source_id uuid NOT NULL,
    name text NOT NULL,
    step text NOT NULL,
    is_proposed boolean NOT NULL,
    head text NOT NULL,
    base text NOT NULL,
    test_number bigint NOT NULL,
    flight uuid NOT NULL,
    run bigint NOT NULL,
    state text NOT NULL,
    reason text NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    updated_at timestamptz NOT NULL,
    CONSTRAINT pull_checks_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT pull_checks_name_key UNIQUE (org_id, pull_request_id, source_id, is_proposed, step),
    CONSTRAINT pull_checks_pull_request_fkey FOREIGN KEY (org_id, pull_request_id) REFERENCES git.pull_requests (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT pull_checks_name_check CHECK (octet_length(name) BETWEEN 1 AND 100 AND octet_length(step) <= 200),
    CONSTRAINT pull_checks_commit_check CHECK (length(head) IN (40, 64) AND length(base) IN (40, 64)),
    CONSTRAINT pull_checks_number_check CHECK (test_number >= 0 AND run >= 0),
    CONSTRAINT pull_checks_state_check CHECK (state IN ('pending', 'passed', 'failed', 'canceled', 'not_applicable')),
    CONSTRAINT pull_checks_reason_check CHECK (octet_length(reason) <= 200)
);

CREATE INDEX pull_checks_org_id_repository_id_idx ON git.pull_checks (org_id, repository_id);

SELECT kernel.wall('git.pull_checks');

COMMENT ON TABLE git.pull_checks IS 'class=operational; about=the last result of each pipeline and step that ran for a pull request, which the rules of a merge read';
COMMENT ON COLUMN git.pull_checks.org_id IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.id IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.repository_id IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.pull_request_id IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.source_id IS 'class=operational; note=the id of the pipeline that ran';
COMMENT ON COLUMN git.pull_checks.name IS 'class=operational; note=the name of the pipeline when it reported';
COMMENT ON COLUMN git.pull_checks.step IS 'class=operational; note=the step the result is of, empty for the pipeline as a whole';
COMMENT ON COLUMN git.pull_checks.is_proposed IS 'class=operational; note=the pipeline file of the change was run and not the one of the target, which no rule rests on';
COMMENT ON COLUMN git.pull_checks.head IS 'class=operational; note=the commit of the change that was tested';
COMMENT ON COLUMN git.pull_checks.base IS 'class=operational; note=the commit of the target it was merged with, an older one than the target is at now makes the result old';
COMMENT ON COLUMN git.pull_checks.test_number IS 'class=operational; note=which merge to test the run is of, an earlier one never replaces a later one';
COMMENT ON COLUMN git.pull_checks.flight IS 'class=operational; note=the id of the run';
COMMENT ON COLUMN git.pull_checks.run IS 'class=operational; note=the number of the run, an earlier run of the same merge never replaces a later one';
COMMENT ON COLUMN git.pull_checks.state IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.reason IS 'class=operational; note=a sentence or a code of the platform for why it ended so, no text of a customer';
COMMENT ON COLUMN git.pull_checks.started_at IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.ended_at IS 'class=operational';
COMMENT ON COLUMN git.pull_checks.updated_at IS 'class=operational';
