-- The merge of a pull request (docs/architecture/git/review.md): what a rule asks of one, the results that are checks, how a repository merges,
-- and what a merge that was decided and not yet recorded is of.

-- What a rule of refs asks of a merge into a branch it covers. Empty asks nothing, which is what the rules there are ask, and what one the
-- build that runs while this file does makes asks.
ALTER TABLE git.ref_rules ADD COLUMN required_approvals integer;
ALTER TABLE git.ref_rules ADD COLUMN required_checks text[];
ALTER TABLE git.ref_rules ADD COLUMN merge_asks text[];

COMMENT ON COLUMN git.ref_rules.required_approvals IS 'class=operational; note=how many approvals that count a pull request needs, empty for none';
COMMENT ON COLUMN git.ref_rules.required_checks IS 'class=operational; note=the names of the checks that must have passed for the commit that is merged';
COMMENT ON COLUMN git.ref_rules.merge_asks IS 'class=operational; note=up_to_date is a source that holds the newest of the target, threads_resolved is no open thread, empty asks nothing';

-- What a merge passed that a rule asked for, and why the one who made it said so.
ALTER TABLE git.pull_requests ADD COLUMN merge_bypassed text[];
ALTER TABLE git.pull_requests ADD COLUMN merge_reason_sealed bytea;

COMMENT ON COLUMN git.pull_requests.merge_bypassed IS 'class=operational; note=what the rules asked and the merge went past, by code, empty for a merge that kept them';
COMMENT ON COLUMN git.pull_requests.merge_reason_sealed IS 'class=secret; enc=sealed; purpose=why the rules were passed; retention=row-lifetime; note=of the last merge that was asked for past the rules, and it counts only beside merge_bypassed';

-- A merge is a commit that is decided, given to Git and recorded, as every other the server makes, and says which pull request it lands.
ALTER TABLE git.commit_intents ADD COLUMN pull_request_id uuid;
ALTER TABLE git.commit_intents ADD COLUMN merge_method text;
ALTER TABLE git.commit_intents ADD COLUMN merge_head text;
ALTER TABLE git.commit_intents ADD COLUMN merge_bypassed text[];
ALTER TABLE git.commit_intents ADD COLUMN drop_branch text;

COMMENT ON COLUMN git.commit_intents.pull_request_id IS 'class=operational; note=the pull request the commit merges, empty for a commit of files';
COMMENT ON COLUMN git.commit_intents.merge_method IS 'class=operational';
COMMENT ON COLUMN git.commit_intents.merge_head IS 'class=operational; note=the commit of the source that is merged';
COMMENT ON COLUMN git.commit_intents.merge_bypassed IS 'class=operational; note=what the rules asked and the merge goes past, by code';
COMMENT ON COLUMN git.commit_intents.drop_branch IS 'class=operational; note=the source branch when the same move removes it';

-- A commit that has results or was judged for a merge. It is the row both a result and a merge lock before they read or write the results of the
-- commit, so that a run that starts while a merge is decided is either seen by it or comes after it: a result that is not there cannot be locked.
CREATE TABLE git.checked_commits (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    commit_id text NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT checked_commits_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT checked_commits_commit_key UNIQUE (org_id, repository_id, commit_id),
    CONSTRAINT checked_commits_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT checked_commits_commit_check CHECK (length(commit_id) IN (40, 64))
);

-- The results for a commit, one for each name, whoever ran it: the last word on that name. It holds what a rule reads and what a page shows
-- beside a commit; the run itself is where it ran.
CREATE TABLE git.checks (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    commit_id text NOT NULL,
    name text NOT NULL,
    state text NOT NULL,
    source text NOT NULL,
    source_id uuid NOT NULL,
    flight uuid,
    run bigint NOT NULL,
    event text NOT NULL,
    reason text NOT NULL,
    summary text NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    updated_at timestamptz NOT NULL,
    CONSTRAINT checks_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT checks_name_key UNIQUE (org_id, repository_id, commit_id, name),
    CONSTRAINT checks_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT checks_commit_check CHECK (length(commit_id) IN (40, 64)),
    CONSTRAINT checks_name_check CHECK (octet_length(name) BETWEEN 1 AND 200),
    CONSTRAINT checks_state_check CHECK (state IN ('pending', 'passed', 'failed', 'canceled', 'not_applicable')),
    CONSTRAINT checks_source_check CHECK (source IN ('pipeline')),
    CONSTRAINT checks_run_check CHECK (run >= 0),
    CONSTRAINT checks_text_check CHECK (octet_length(reason) <= 64 AND octet_length(summary) <= 200)
);

-- How a repository merges. A repository with no row merges in every way, with a merge commit unless another is chosen.
CREATE TABLE git.merge_settings (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    methods text[] NOT NULL,
    default_method text NOT NULL,
    is_source_deleted boolean NOT NULL,
    merge_template text NOT NULL,
    squash_template text NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT merge_settings_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT merge_settings_repository_key UNIQUE (org_id, repository_id),
    CONSTRAINT merge_settings_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT merge_settings_methods_check CHECK (methods <@ ARRAY['merge', 'squash', 'rebase'] AND cardinality(methods) BETWEEN 1 AND 3 AND default_method = ANY (methods)),
    CONSTRAINT merge_settings_templates_check CHECK (octet_length(merge_template) <= 4096 AND octet_length(squash_template) <= 4096)
);

SELECT kernel.wall('git.checked_commits');
SELECT kernel.wall('git.checks');
SELECT kernel.wall('git.merge_settings');

COMMENT ON TABLE git.checked_commits IS 'class=operational; about=the commits that have results or were judged for a merge, each the lock of its results';
COMMENT ON COLUMN git.checked_commits.org_id IS 'class=operational';
COMMENT ON COLUMN git.checked_commits.id IS 'class=operational';
COMMENT ON COLUMN git.checked_commits.repository_id IS 'class=operational';
COMMENT ON COLUMN git.checked_commits.commit_id IS 'class=operational';
COMMENT ON COLUMN git.checked_commits.created_at IS 'class=operational';
COMMENT ON TABLE git.checks IS 'class=operational; about=the last result of each check of a commit, which the rules of a merge read';
COMMENT ON COLUMN git.checks.org_id IS 'class=operational';
COMMENT ON COLUMN git.checks.id IS 'class=operational';
COMMENT ON COLUMN git.checks.repository_id IS 'class=operational';
COMMENT ON COLUMN git.checks.commit_id IS 'class=operational';
COMMENT ON COLUMN git.checks.name IS 'class=operational; note=the pipeline, or the pipeline and the step with a slash between';
COMMENT ON COLUMN git.checks.state IS 'class=operational';
COMMENT ON COLUMN git.checks.source IS 'class=operational; note=what kind of thing reports it';
COMMENT ON COLUMN git.checks.source_id IS 'class=operational; note=the id of the pipeline';
COMMENT ON COLUMN git.checks.flight IS 'class=operational; note=the id of the run';
COMMENT ON COLUMN git.checks.run IS 'class=operational; note=the number of the run in its pipeline, an earlier run never replaces a later one';
COMMENT ON COLUMN git.checks.event IS 'class=operational; note=what started the run';
COMMENT ON COLUMN git.checks.reason IS 'class=operational; note=a code for why it ended as it did, or why it did not apply';
COMMENT ON COLUMN git.checks.summary IS 'class=operational; note=a sentence of the platform for the page, no text of a customer';
COMMENT ON COLUMN git.checks.started_at IS 'class=operational';
COMMENT ON COLUMN git.checks.ended_at IS 'class=operational';
COMMENT ON COLUMN git.checks.updated_at IS 'class=operational';
COMMENT ON TABLE git.merge_settings IS 'class=operational; about=how the pull requests of a repository are merged';
COMMENT ON COLUMN git.merge_settings.org_id IS 'class=operational';
COMMENT ON COLUMN git.merge_settings.id IS 'class=operational';
COMMENT ON COLUMN git.merge_settings.repository_id IS 'class=operational';
COMMENT ON COLUMN git.merge_settings.methods IS 'class=operational; note=the ways that may be chosen';
COMMENT ON COLUMN git.merge_settings.default_method IS 'class=operational';
COMMENT ON COLUMN git.merge_settings.is_source_deleted IS 'class=operational; note=a merge removes the source branch unless the one who merges says otherwise';
COMMENT ON COLUMN git.merge_settings.merge_template IS 'class=customer-content; note=the message of a merge commit, with names in braces for the number, the title and the branches';
COMMENT ON COLUMN git.merge_settings.squash_template IS 'class=customer-content; note=the message of a squash commit';
COMMENT ON COLUMN git.merge_settings.updated_at IS 'class=operational';
