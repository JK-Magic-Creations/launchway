-- A resource whose module hides it from its own lists, as a repository or a pipeline in the trash is, is left out of a Project's list
-- too. A build from before neither writes nor reads the column: the pass after a change of build sets it from what the module holds.
ALTER TABLE kernel.resources ADD COLUMN hidden_at timestamptz;

COMMENT ON COLUMN kernel.resources.hidden_at IS 'class=operational; note=when the module left it out of its own lists, and so a Project list does, none while it is in them';
