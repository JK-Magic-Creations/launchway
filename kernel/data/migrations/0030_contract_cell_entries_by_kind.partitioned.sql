-- The installation's trail of one kind, newest first by the ledger's recording time.
CREATE INDEX cell_entries_topic_txn_at_id_idx ON kernel.cell_entries (topic, txn_at, id);
