-- The refusal of a change to the record of a storage root from any login but the owner (kernel.storage_roots_owner_only, made by the
-- file before this one) runs on every update and delete of a row. A trigger changes what the writes of a build already running do, so
-- it is added after the rollout of the build that made the table, in a file of its own.
CREATE TRIGGER storage_roots_owner_only BEFORE UPDATE OR DELETE ON kernel.storage_roots
    FOR EACH ROW EXECUTE FUNCTION kernel.storage_roots_owner_only();
