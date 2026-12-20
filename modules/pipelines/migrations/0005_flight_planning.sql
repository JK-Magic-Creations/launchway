-- What a Flight keeps of its planning: whether the ref a Station read was a branch, a tag or a commit (the conditions of the steps read
-- it), why a Flight failed before any step ran, and the problems of a definition that could not be planned. A Flight that has not been
-- planned holds none of them. The shape of the values is checked by the file after this one, and those checks are proven on the rows an
-- earlier build wrote by the file after that.
ALTER TABLE pipelines.flights ADD COLUMN ref_kind text;
ALTER TABLE pipelines.flights ADD COLUMN cause text;
ALTER TABLE pipelines.flights ADD COLUMN problems jsonb;

COMMENT ON COLUMN pipelines.flights.ref_kind IS 'class=operational; note=what the ref named when a Station read the definition: branch, tag or commit';
COMMENT ON COLUMN pipelines.flights.cause IS 'class=operational; note=a code that says why a Flight ended failed before any step ran, such as definition_invalid';
COMMENT ON COLUMN pipelines.flights.problems IS 'class=operational; note=the problems of a definition that could not be planned, a JSON array of at most one hundred, with line and column, holding no value of any secret';
