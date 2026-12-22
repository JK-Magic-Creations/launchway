-- The member who made each service account, so that an Owner who removes that member sees what they leave behind. It is empty for an
-- account made before this file, and for one no member made: that means not recorded, and the audit trail has the entry of its making.
-- It refers to no member: the account outlives its maker, and a reference would lock the members, whom every request reads.
ALTER TABLE kernel.service_accounts ADD COLUMN created_by uuid;

COMMENT ON COLUMN kernel.service_accounts.created_by IS 'class=operational; note=the member who made the account, a random id, unset when that was not recorded';
