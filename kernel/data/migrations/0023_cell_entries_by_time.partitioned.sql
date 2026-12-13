-- The installation's trail, newest first by the ledger's recording time: the read with no filter.
CREATE INDEX cell_entries_txn_at_id_idx ON kernel.cell_entries (txn_at, id);
