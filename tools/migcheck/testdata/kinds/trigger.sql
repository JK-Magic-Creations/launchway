CREATE TRIGGER things_guard BEFORE INSERT OR UPDATE ON kernel.things FOR EACH ROW EXECUTE FUNCTION kernel.things_guard();
