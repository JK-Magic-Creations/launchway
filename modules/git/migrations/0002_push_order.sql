-- The order of the pushes of an Organization: one number for each push, taken in the unit that records the push, on one row for the
-- Organization, so two pushes are numbered in the order their units commit whatever the clocks of the servers say. A push that follows
-- another has a larger number; a module that acts on pushes orders the pushes of one ref by it.
CREATE TABLE git.push_counters (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    last_order bigint NOT NULL,
    CONSTRAINT push_counters_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT push_counters_last_order_check CHECK (last_order > 0)
);

CREATE UNIQUE INDEX push_counters_org_id_key ON git.push_counters (org_id);

SELECT kernel.wall('git.push_counters');

COMMENT ON TABLE git.push_counters IS 'class=operational; about=the number of the last push of each Organization, which numbers the next one';
COMMENT ON COLUMN git.push_counters.org_id IS 'class=operational';
COMMENT ON COLUMN git.push_counters.id IS 'class=operational';
COMMENT ON COLUMN git.push_counters.last_order IS 'class=operational; note=the number the last push was given';
