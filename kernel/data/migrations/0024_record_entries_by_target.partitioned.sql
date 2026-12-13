-- An Organization's trail of one thing, newest first by the ledger's recording time.
CREATE INDEX record_entries_org_id_target_id_txn_at_id_idx ON kernel.record_entries (org_id, target_id, txn_at, id);
