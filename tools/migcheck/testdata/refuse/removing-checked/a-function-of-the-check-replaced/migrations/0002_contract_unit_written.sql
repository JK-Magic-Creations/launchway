CREATE OR REPLACE FUNCTION kernel.unit_written() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
