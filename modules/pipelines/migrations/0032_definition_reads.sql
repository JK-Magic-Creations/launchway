-- How often the definition of a Flight could not be read because the Git server did not answer: the read is asked for again, after a longer
-- pause each time, and the Flight fails after the last. Null in the rows an earlier build wrote, which means none.
ALTER TABLE pipelines.flights ADD COLUMN failed_reads int4;

COMMENT ON COLUMN pipelines.flights.failed_reads IS 'class=operational; note=how many times a Station could not read the definition of the Flight because the Git server did not answer';
