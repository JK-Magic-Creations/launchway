-- The checks that 0053 and 0054 added NOT VALID are checked against every row now, in a file of their own: the scan holds the lock of the
-- table for as long as its transaction lasts, and the file adds nothing.

ALTER TABLE kernel.record_entries VALIDATE CONSTRAINT record_entries_actor_kind_check;
ALTER TABLE kernel.record_entries VALIDATE CONSTRAINT record_entries_via_check;
ALTER TABLE kernel.role_replicas VALIDATE CONSTRAINT role_replicas_previous_key_check;
