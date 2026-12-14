-- A change to an Organization's value of a setting of a module is recorded: the database refuses it in a transaction marked as
-- housekeeping. A trigger changes what the writes of a build already running do, so it is added after the rollout of the build
-- that made the table, in a file of its own.
CREATE TRIGGER module_settings_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.module_settings
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
