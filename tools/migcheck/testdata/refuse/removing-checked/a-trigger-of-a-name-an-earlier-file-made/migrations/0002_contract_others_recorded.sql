CREATE TRIGGER things_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.others FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
