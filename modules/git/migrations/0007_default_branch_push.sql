-- Whether the default branch of a repository is open to everyone who may push. It is not, for every repository there is and every new one:
-- a push to it asks for a permission of its own (git.push_default), because what is on the default branch is what the secrets of the
-- repository's pipelines are given to. The build that runs while this file does does not read the column.
ALTER TABLE git.repositories ADD COLUMN is_default_push_open boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN git.repositories.is_default_push_open IS 'class=operational; note=an Owner let everyone who may push move the default branch';
