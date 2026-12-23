-- Proves the check the file before added, in a transaction that takes no lock against writes. It is the last removing file of running pull
-- requests: none starts a Flight before the ledger of migrations holds it (PullsReady), because a server of the older build reads the
-- definition of such a Flight at the change and not at its target.
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_pull_secrets_check;
