-- A Flight that repeats another says which one, by its id and its number, and what the first was for: the conditions of its steps and the rules
-- of the Stations read that. The check is on a table an older build writes, so it comes after the rollout. NOT VALID, so that no lock is held
-- to read every row; the next file proves it.
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_rerun_check CHECK (rerun_of IS NULL AND rerun_of_number IS NULL OR rerun_of IS NOT NULL AND rerun_of_number IS NOT NULL AND event IS NOT NULL) NOT VALID;
