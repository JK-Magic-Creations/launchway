CREATE TABLE kernel.things (id uuid NOT NULL, note text);
CREATE FUNCTION kernel.things_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
