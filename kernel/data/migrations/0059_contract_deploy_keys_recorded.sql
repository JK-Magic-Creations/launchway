-- Adding and removing a deploy key is recorded: the database refuses either in a transaction marked as housekeeping. The time a key was
-- last used is bookkeeping and is not recorded, so a sign-in changes no entry, and an update is not refused.
CREATE TRIGGER deploy_keys_recorded BEFORE INSERT OR DELETE ON kernel.deploy_keys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
