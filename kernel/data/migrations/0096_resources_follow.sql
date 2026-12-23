-- A resource may follow another: a pipeline follows its repository. While it follows, a person who moves the one it follows moves it
-- too. A person who moves it elsewhere stops that, and moving it back beside the one it follows starts it again. A build from before
-- reads and writes neither column: what it places follows nothing.
ALTER TABLE kernel.resources ADD COLUMN follows_id uuid;
ALTER TABLE kernel.resources ADD COLUMN is_following boolean NOT NULL DEFAULT true;

COMMENT ON COLUMN kernel.resources.follows_id IS 'class=operational; note=the id of the resource this one follows, none when it follows nothing';
COMMENT ON COLUMN kernel.resources.is_following IS 'class=operational; note=whether it goes where the one it follows is moved, and a person who moved it elsewhere stopped that';
