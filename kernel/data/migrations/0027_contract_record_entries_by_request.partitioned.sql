-- An Organization's trail of one request, newest first by the ledger's recording time.
CREATE INDEX record_entries_org_id_request_txn_at_id_idx ON kernel.record_entries (org_id, request, txn_at, id);
