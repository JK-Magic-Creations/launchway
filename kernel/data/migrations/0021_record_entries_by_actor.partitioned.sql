-- An Organization's trail of one actor, newest first by the ledger's recording time.
CREATE INDEX record_entries_org_id_actor_ref_txn_at_id_idx ON kernel.record_entries (org_id, actor_ref, txn_at, id);
