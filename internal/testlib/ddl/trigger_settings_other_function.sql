DROP TRIGGER IF EXISTS module_settings_recorded ON kernel.module_settings;
CREATE TRIGGER module_settings_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.module_settings FOR EACH ROW EXECUTE FUNCTION kernel.job_orgs_bound();
