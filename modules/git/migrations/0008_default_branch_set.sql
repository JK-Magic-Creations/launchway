-- When the default branch of a repository was last made another, by the clock of the database. A run from before that is not given what the new
-- default branch may use by being run again. Empty while it has not changed since this file, or was changed by a server of the build before.
ALTER TABLE git.repositories ADD COLUMN default_branch_set_at timestamptz;

COMMENT ON COLUMN git.repositories.default_branch_set_at IS 'class=operational; note=when the default branch was last made another one, empty when it has not been';
