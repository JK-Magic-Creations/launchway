CREATE OR REPLACE TRIGGER things_recorded BEFORE INSERT OR UPDATE ON kernel.things FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
