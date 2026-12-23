-- Whether the default branch of a repository is open to everyone who may push. It is not, for every repository there is and every new one:
-- a push to it asks for a permission of its own (git.push_default), because what is on the default branch is what the secrets of the
-- repository's pipelines are given to. The build that runs while this file does does not read the column.
ALTER TABLE git.repositories ADD COLUMN default_push_opened_at timestamptz;

COMMENT ON COLUMN git.repositories.default_push_opened_at IS 'class=operational; note=when an Owner let everyone who may push move the default branch, not set while only maintainers and Owners may';
