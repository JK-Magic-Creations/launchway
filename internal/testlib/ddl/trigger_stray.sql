CREATE TRIGGER stray_guard BEFORE INSERT ON kernel.reserved_slugs FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
