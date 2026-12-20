-- How far the modules' hooks on Projects have been told of the Projects an Organization already had. A module whose hooks are new to a
-- server (it was added, or began to hook Projects) is told of each Project that exists as if it had just been made (Hooks.Created), a
-- page of them at a time by a job; this row says, for the Organization and the module, after which Project (by id) the job goes on and
-- whether it is done (is_done). No row means the job has not begun for that module.
CREATE TABLE kernel.project_hook_marks (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    module text NOT NULL,
    after_id uuid NOT NULL,
    is_done boolean NOT NULL DEFAULT false,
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
