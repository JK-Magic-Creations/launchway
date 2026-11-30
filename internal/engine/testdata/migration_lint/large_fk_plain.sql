-- compat: additive
-- existing: events runs
-- class: events grows
-- class: runs grows
-- want: large-constraint-one-step
ALTER TABLE events ADD CONSTRAINT events_run_fk FOREIGN KEY (run_id) REFERENCES runs(id);
