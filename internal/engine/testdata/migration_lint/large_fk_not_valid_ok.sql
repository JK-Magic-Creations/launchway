-- compat: additive
-- existing: events runs
-- class: events grows
-- class: runs grows
-- want:
ALTER TABLE events ADD CONSTRAINT events_run_fk FOREIGN KEY (run_id) REFERENCES runs(id) NOT VALID;
