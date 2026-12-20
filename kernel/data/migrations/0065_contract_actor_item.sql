-- The check that 0064 added NOT VALID is checked against every row now, in a file of their own: the scan holds the lock of the table
-- for as long as its transaction lasts, and the file adds nothing.

ALTER TABLE kernel.record_entries VALIDATE CONSTRAINT record_entries_actor_kind_check;
