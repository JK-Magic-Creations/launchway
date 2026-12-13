CREATE TABLE IF NOT EXISTS kernel.organizations (id uuid NOT NULL, CONSTRAINT organizations_pkey PRIMARY KEY (id));
CREATE TRIGGER org_guard2 BEFORE UPDATE ON kernel.organizations FOR EACH ROW EXECUTE FUNCTION kernel.organizations_guard();
