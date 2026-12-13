-- The installation's trail about one Organization, newest first by the ledger's recording time.
CREATE INDEX cell_entries_subject_org_id_txn_at_id_idx ON kernel.cell_entries (subject_org_id, txn_at, id);
