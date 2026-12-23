-- When the interval of a push mirror next comes. One row for a mirror that has an interval and is enabled: the one job that pushes it
-- again names the moment in it, so a job that names another moment, which an earlier change or an older build left waiting, does
-- nothing. It is a table of its own so that keeping the time records nothing by itself: the push it leads to has its own entry.
CREATE TABLE git.push_mirror_schedules (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    due_at timestamptz NOT NULL,
    CONSTRAINT push_mirror_schedules_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT push_mirror_schedules_mirror_fkey FOREIGN KEY (org_id, id) REFERENCES git.push_mirrors (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE
);

SELECT kernel.wall('git.push_mirror_schedules');

COMMENT ON TABLE git.push_mirror_schedules IS 'class=operational; about=when the interval of each push mirror that has one is next due';
COMMENT ON COLUMN git.push_mirror_schedules.org_id IS 'class=operational';
COMMENT ON COLUMN git.push_mirror_schedules.id IS 'class=operational';
COMMENT ON COLUMN git.push_mirror_schedules.due_at IS 'class=operational; note=when the job of the interval is next due';
