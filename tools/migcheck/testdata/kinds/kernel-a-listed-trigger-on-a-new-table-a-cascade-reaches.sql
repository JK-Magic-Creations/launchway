CREATE TABLE kernel.kchild (id uuid NOT NULL, org_id uuid, CONSTRAINT kchild_pkey PRIMARY KEY (id), CONSTRAINT kchild_org_fkey FOREIGN KEY (org_id) REFERENCES kernel.organizations (id) ON DELETE CASCADE);
CREATE TRIGGER kchild_guard BEFORE INSERT OR UPDATE OR DELETE ON kernel.kchild FOR EACH ROW EXECUTE FUNCTION kernel.job_orgs_bound();
