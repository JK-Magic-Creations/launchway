-- A change to a person, a passkey or a membership is recorded: the database refuses it in a transaction marked as housekeeping.
-- A trigger changes what the writes of a build already running do, so it is added after the rollout of the build that made these
-- tables, in a file of its own.
CREATE TRIGGER people_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.people
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER person_passkeys_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.person_passkeys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER memberships_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.memberships
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
