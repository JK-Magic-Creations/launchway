-- How far the modules' hooks on Projects have been told of the Projects an Organization already had. A module whose hooks are new to a
-- server (it was added, or began to hook Projects) is told of each Project that exists as if it had just been made (Hooks.Created), a
-- page of them at a time by a job; this row says, for the Organization and the module, after which Project (by id) the job goes on and
-- whether it is done (is_done). No row means the job has not begun for that module.
-- The catch-up ends with a second look. A Project made on a build that was still running during a rollout, and not told to a module,
-- may have an id below the module's mark: the id order that the catch-up walks does not show it. began_at is when the catch-up for the
-- module began; once the walk reached the end (is_done), the job waits a while and looks again at the Projects made or changed since
-- began_at, each told once more (Created is idempotent), and sets settled_at. A mark with no settled_at is not finished. A server
-- that starts and finds that something changed since a mark settled (a build from before may have served meanwhile) reopens it:
-- settled_at is cleared and began_at moves to shortly before the mark was settled.
CREATE TABLE kernel.project_hook_marks (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    module text NOT NULL,
    after_id uuid NOT NULL,
    is_done boolean NOT NULL DEFAULT false,
    began_at timestamptz NOT NULL DEFAULT now(),
    settled_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT project_hook_marks_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT project_hook_marks_org_id_module_key UNIQUE (org_id, module),
    CONSTRAINT project_hook_marks_module_check CHECK (length(module) BETWEEN 2 AND 40 AND module ~ '^[a-z][a-z0-9_]*$')
);

SELECT kernel.wall('kernel.project_hook_marks');

COMMENT ON TABLE kernel.project_hook_marks IS 'class=operational; about=how far the hooks of each module on Projects have been told of the Projects an Organization already had';
COMMENT ON COLUMN kernel.project_hook_marks.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.project_hook_marks.id IS 'class=operational; note=derived from the Organization and the module';
COMMENT ON COLUMN kernel.project_hook_marks.module IS 'class=operational; note=the name of a module';
COMMENT ON COLUMN kernel.project_hook_marks.after_id IS 'class=operational; note=the id of the last Project the module was told of, in the order of ids';
COMMENT ON COLUMN kernel.project_hook_marks.is_done IS 'class=operational';
COMMENT ON COLUMN kernel.project_hook_marks.updated_at IS 'class=operational';
COMMENT ON COLUMN kernel.project_hook_marks.began_at IS 'class=operational; note=when the catch-up of the module began: the second look reads the Projects made or changed since';
COMMENT ON COLUMN kernel.project_hook_marks.settled_at IS 'class=operational; note=when the second look at the Projects made since the catch-up began was done';
