-- A resource whose module hides it from its own lists, as a repository or a pipeline in the trash is, is left out of a Project's list
-- too. A build from before neither writes nor reads the column: the pass after a change of build sets it from what the module holds.
ALTER TABLE kernel.resources ADD COLUMN is_hidden boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN kernel.resources.is_hidden IS 'class=operational; note=whether the module leaves it out of its own lists, and so a Project list leaves it out';
