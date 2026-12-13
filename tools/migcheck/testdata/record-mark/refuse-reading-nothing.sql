CREATE TRIGGER m AFTER INSERT ON kernel.record_entries FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_recorded();
