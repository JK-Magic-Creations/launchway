CREATE TABLE kernel.things (id uuid NOT NULL, note text);
CREATE FUNCTION kernel.refuse_unrecorded() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
