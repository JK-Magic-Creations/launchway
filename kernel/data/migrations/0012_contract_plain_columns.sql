-- The columns that held the same things in the clear are gone; the sealed and referencing columns of 0010 replace them.
-- Nothing is copied across: sealing needs the keys of each Organization, which only the program holds. A job queued in the clear
-- before this migration has no sealed payload, so it is parked with that reason when it is claimed, and the other jobs of its
-- Organization run. A name kept in the clear is gone and is set again through the program.
ALTER TABLE kernel.organizations DROP COLUMN name;
ALTER TABLE kernel.organization_create_keys DROP COLUMN principal;
ALTER TABLE kernel.organization_create_keys DROP COLUMN name;
ALTER TABLE kernel.jobs DROP COLUMN payload;
ALTER TABLE kernel.jobs DROP COLUMN last_error;
ALTER TABLE kernel.jobs VALIDATE CONSTRAINT jobs_payload_sealed_check;
ALTER TABLE kernel.jobs VALIDATE CONSTRAINT jobs_last_error_sealed_check;
