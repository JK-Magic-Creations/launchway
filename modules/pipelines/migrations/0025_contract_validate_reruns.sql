-- Proves the checks the file before added, in a transaction that takes no lock against writes. It is the last removing file of running a
-- Flight again: no Flight is repeated before the ledger of migrations holds it (RerunsReady), because a server of the older build does not know
-- that a repeat can be kept from its secrets, nor the images its steps must run in.
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_cancel_requested_by_kind_check;
ALTER TABLE pipelines.flights VALIDATE CONSTRAINT flights_rerun_check;
