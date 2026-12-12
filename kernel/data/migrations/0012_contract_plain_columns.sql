-- The columns that held the same things in the clear are gone; the sealed and referencing columns of 0010 replace them.
ALTER TABLE kernel.organizations DROP COLUMN name;
ALTER TABLE kernel.organization_create_keys DROP COLUMN principal;
ALTER TABLE kernel.organization_create_keys DROP COLUMN name;
ALTER TABLE kernel.jobs DROP COLUMN payload;
ALTER TABLE kernel.jobs DROP COLUMN last_error;
ALTER TABLE kernel.jobs VALIDATE CONSTRAINT jobs_payload_sealed_check;
ALTER TABLE kernel.jobs VALIDATE CONSTRAINT jobs_last_error_sealed_check;
