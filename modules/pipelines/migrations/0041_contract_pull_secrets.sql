-- A Flight for a pull request says that its steps are given no secret, whichever server wrote it: a change nobody has agreed to is never run
-- with one. The check is on a table an older build writes, so it comes after the rollout. NOT VALID, so that no lock is held to read every row;
-- the next file proves it.
ALTER TABLE pipelines.flights ADD CONSTRAINT flights_pull_secrets_check CHECK (event IS DISTINCT FROM 'pull_request' OR secrets_withheld IS NOT NULL) NOT VALID;
