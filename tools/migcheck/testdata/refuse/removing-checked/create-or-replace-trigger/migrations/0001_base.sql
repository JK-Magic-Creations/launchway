CREATE TABLE kernel.things (id uuid NOT NULL, note text);
CREATE TABLE kernel.others (id uuid NOT NULL);
CREATE FUNCTION kernel.refuse_unrecorded() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER things_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.things FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
