-- An Organization's trail of one kind, newest first by the ledger's recording time.
CREATE INDEX record_entries_org_id_topic_txn_at_id_idx ON kernel.record_entries (org_id, topic, txn_at, id);
