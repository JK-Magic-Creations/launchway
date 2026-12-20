-- The checks of 0006 are proven on every row: the rows an earlier build wrote hold to the same shape the module now enforces.
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_ref_kind_check;
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_cause_check;
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_problems_check;
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_definition_commit_check;
