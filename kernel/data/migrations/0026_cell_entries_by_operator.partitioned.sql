-- The installation's trail of one operator, newest first by the ledger's recording time.
CREATE INDEX cell_entries_operator_ref_txn_at_id_idx ON kernel.cell_entries (operator_ref, txn_at, id);
