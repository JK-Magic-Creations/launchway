-- The merge of a pull request (docs/architecture/git/review.md): how many approvals a rule asks for, and what a merge that was decided and is
-- not yet recorded is of.

-- Empty asks for none, which is what the rules there are ask, and what one the build that runs while this file does makes asks.
ALTER TABLE git.ref_rules ADD COLUMN required_approvals integer;

COMMENT ON COLUMN git.ref_rules.required_approvals IS 'class=operational; note=how many approvals that count a pull request into a branch of the rule needs, empty for none';

-- A merge is a commit that is decided, given to Git and recorded, as every other the server makes, and says which pull request it lands.
ALTER TABLE git.commit_intents ADD COLUMN pull_request_id uuid;
ALTER TABLE git.commit_intents ADD COLUMN merge_method text;
ALTER TABLE git.commit_intents ADD COLUMN merge_head text;
ALTER TABLE git.commit_intents ADD COLUMN drop_branch text;

COMMENT ON COLUMN git.commit_intents.pull_request_id IS 'class=operational; note=the pull request the commit merges, empty for a commit of files';
COMMENT ON COLUMN git.commit_intents.merge_method IS 'class=operational; note=merge, squash or rebase';
COMMENT ON COLUMN git.commit_intents.merge_head IS 'class=operational; note=the commit of the source that is merged';
COMMENT ON COLUMN git.commit_intents.drop_branch IS 'class=operational; note=the source branch when the same move removes it, empty when it stays';
