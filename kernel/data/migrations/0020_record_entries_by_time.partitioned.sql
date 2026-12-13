-- An Organization's trail, newest first by the ledger's recording time: the read with no filter.
CREATE INDEX record_entries_org_id_txn_at_id_idx ON kernel.record_entries (org_id, txn_at, id);
