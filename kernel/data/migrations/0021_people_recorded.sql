-- A change to a person, a passkey or a membership is recorded: the database refuses it in a transaction marked as housekeeping.
-- The tables are of the foundation schema, made before the first release, so no build that writes them without these triggers
-- ever ran: the triggers are an ordinary file of the foundation, applied with the rest.
CREATE TRIGGER people_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.people
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER person_passkeys_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.person_passkeys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER memberships_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.memberships
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
