-- A change of a table's rows is recorded: the database refuses it in a transaction marked as housekeeping. Added after the rollout.
CREATE TRIGGER things_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.things
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
