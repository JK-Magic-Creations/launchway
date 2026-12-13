CREATE FUNCTION kernel.refuse_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$;
CREATE TABLE kernel.kchild (id uuid NOT NULL, org_id uuid, CONSTRAINT kchild_pkey PRIMARY KEY (id), CONSTRAINT kchild_org_fkey FOREIGN KEY (org_id) REFERENCES kernel.organizations (id) ON DELETE CASCADE);
CREATE INDEX kchild_org_id_idx ON kernel.kchild (org_id);
CREATE TRIGGER kchild_guard BEFORE INSERT OR UPDATE OR DELETE ON kernel.kchild FOR EACH ROW EXECUTE FUNCTION kernel.refuse_delete();
