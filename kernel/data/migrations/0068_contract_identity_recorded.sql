-- Every change to a connection and to a link is recorded: the database refuses it in a transaction marked as housekeeping.
CREATE TRIGGER identity_connections_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.identity_connections
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER external_identities_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.external_identities
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
-- The check on a column an older build writes the table of, so it comes after the rollout: how the person of a session proved who they
-- are. NOT VALID, so that no lock is held to read every row; the next file proves it.
ALTER TABLE kernel.person_sessions ADD CONSTRAINT person_sessions_proved_by_check CHECK (proved_by IS NOT NULL AND (proved_by = 'passkey' OR proved_by = 'provider' AND connection_id IS NOT NULL)) NOT VALID;
