-- Every change to a connection and to a link is recorded: the database refuses it in a transaction marked as housekeeping.
CREATE TRIGGER identity_connections_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.identity_connections
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER external_identities_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.external_identities
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
