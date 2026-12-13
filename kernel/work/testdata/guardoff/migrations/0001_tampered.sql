-- A guard of the kernel turned off: the trigger is there as the kernel made it, but does not fire. The end check of units refuses
-- to start on a database that has one.
ALTER TABLE kernel.org_keys DISABLE TRIGGER org_keys_destroyed_stay;
