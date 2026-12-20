-- The catch-up of the modules' hooks (and of the graph) on an Organization's Projects ends with a second look. A Project made on a
-- build that was still running during a rollout, and not told to a module, may have an id below the module's mark: the id order that
-- the catch-up walks does not show it. began_at is when the catch-up for the module began; once the walk reached the end (is_done),
-- the job waits a while and looks again at the Projects made since began_at, each told once more (Created is idempotent), and sets
-- is_settled. A mark with is_settled null or false is not finished, and one with no began_at began when it was last moved (updated_at). Both are nullable because a build that does not know them still writes the table.
ALTER TABLE kernel.project_hook_marks ADD COLUMN began_at timestamptz;
ALTER TABLE kernel.project_hook_marks ADD COLUMN is_settled boolean;

COMMENT ON COLUMN kernel.project_hook_marks.began_at IS 'class=operational; note=when the catch-up of the module began: the second look reads the Projects made since';
COMMENT ON COLUMN kernel.project_hook_marks.is_settled IS 'class=operational; note=the second look at the Projects made since the catch-up began is done';
