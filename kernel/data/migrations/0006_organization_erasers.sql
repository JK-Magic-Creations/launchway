-- The participants of an Organization's deletion: the names of the parts that keep something of it outside its rows, as the
-- cell that began the deletion had them, in the order they erase. They are written with the step to deleting and never change
-- afterwards, so a server whose configuration lacks one of them can tell, and deletes no row (the rows are what a participant
-- reads to know what it keeps). Empty for an Organization that is not being deleted and for one whose cell had none.
--
-- Each name is a slug; there are at most 32. The CHECK reads the list in its text form, {name,name}, in which the one word
-- null is quoted. It is added NOT VALID here and validated by the next file: every row this file finds has the empty list.
ALTER TABLE kernel.organizations ADD COLUMN erasers text[] NOT NULL DEFAULT '{}';

ALTER TABLE kernel.organizations ADD CONSTRAINT organizations_erasers_check CHECK (
    erasers::text ~ '^[{]("?[a-z][a-z0-9]*(-[a-z0-9]+)*"?(,"?[a-z][a-z0-9]*(-[a-z0-9]+)*"?){0,31})?[}]$'
    AND length(erasers::text) <= 1400
) NOT VALID;

-- The guard of the table of Organizations, as the second file made it, and also refusing:
--   a new Organization with participants of a deletion (organizations_new_active);
--   participants of a deletion written in any change but the step to deleting, and any change to them afterwards
--   (organizations_erasers_fixed).
CREATE OR REPLACE FUNCTION kernel.organizations_guard() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $guard$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'an Organization is never removed: deleted is a state' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_never_removed';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF EXISTS (SELECT 1 FROM kernel.reserved_slugs r WHERE r.word = NEW.slug) THEN
            RAISE EXCEPTION 'the slug is a reserved word' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_slug_reserved';
        END IF;
        IF NEW.state <> 'active' OR NEW.previous_state IS NOT NULL OR NEW.erasers <> '{}' THEN
            RAISE EXCEPTION 'a new Organization is active and has no previous state and no participants of a deletion' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_new_active';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.id <> OLD.id OR NEW.slug <> OLD.slug OR NEW.home_cell <> OLD.home_cell OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'an Organization keeps its id, slug, cell and creation time' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_immutable';
    END IF;
    IF NEW.erasers IS DISTINCT FROM OLD.erasers AND NOT (NEW.state = 'deleting' AND OLD.state IN ('active', 'suspended')) THEN
        RAISE EXCEPTION 'the participants of a deletion are written with the step to deleting and never change' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_erasers_fixed';
    END IF;
    IF NEW.state <> OLD.state THEN
        IF NOT ((OLD.state = 'active' AND NEW.state IN ('suspended', 'deleting'))
                OR (OLD.state = 'suspended' AND NEW.state IN ('active', 'deleting'))
                OR (OLD.state = 'deleting' AND NEW.state = 'deleted')) THEN
            RAISE EXCEPTION 'that is not a step of the line of states' USING ERRCODE = 'check_violation', CONSTRAINT = 'organizations_step';
        END IF;
        NEW.previous_state := OLD.state;
    ELSE
        NEW.previous_state := OLD.previous_state;
    END IF;
    RETURN NEW;
END
$guard$;
