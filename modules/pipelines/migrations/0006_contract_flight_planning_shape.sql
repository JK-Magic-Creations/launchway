-- The shape of what a Flight keeps of its planning, checked in the table as well as by the module: the ref's kind is one of three, the
-- cause is a short code, the problems are a list of at most one hundred, and a Flight that names a definition names the commit it was
-- read at. The rows an earlier build wrote are checked by the file after this one.
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_ref_kind_check CHECK (ref_kind IS NULL OR ref_kind IN ('branch', 'tag', 'commit')) NOT VALID;
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_cause_check CHECK (cause IS NULL OR length(cause) BETWEEN 1 AND 64) NOT VALID;
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_problems_check CHECK (problems IS NULL OR (jsonb_typeof(problems) = 'array' AND jsonb_array_length(problems) <= 100)) NOT VALID;
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_definition_commit_check CHECK (definition_id IS NULL OR revision IS NOT NULL) NOT VALID;
