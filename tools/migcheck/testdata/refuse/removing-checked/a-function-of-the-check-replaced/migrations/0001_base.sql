CREATE TABLE kernel.things (id uuid NOT NULL);
CREATE FUNCTION kernel.unit_written() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;
