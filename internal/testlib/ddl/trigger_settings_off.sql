DROP TRIGGER IF EXISTS module_settings_recorded ON kernel.module_settings;
CREATE TRIGGER module_settings_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.module_settings FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
ALTER TABLE kernel.module_settings DISABLE TRIGGER module_settings_recorded;
