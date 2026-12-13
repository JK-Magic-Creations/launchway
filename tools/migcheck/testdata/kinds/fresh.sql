CREATE TABLE kernel.others (id uuid NOT NULL);
CREATE FUNCTION kernel.others_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER others_guard BEFORE INSERT ON kernel.others FOR EACH ROW EXECUTE FUNCTION kernel.others_guard();
