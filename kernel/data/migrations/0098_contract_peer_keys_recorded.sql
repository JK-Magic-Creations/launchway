-- A change to a peer key is recorded in the installation's trail, as a key of the directory is: the database refuses it in a
-- transaction marked as housekeeping, which records nothing (kernel.refuse_unrecorded).
CREATE TRIGGER peer_keys_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.peer_keys
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
