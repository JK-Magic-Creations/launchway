CREATE TRIGGER unit_recorded AFTER UPDATE ON kernel.record_entries REFERENCING NEW TABLE AS recorded
    FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_recorded();
