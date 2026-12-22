-- Every change to a link is recorded, as every change to a connection is. A file of its own: servers use both tables by now, in one
-- transaction.
CREATE TRIGGER external_identities_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.external_identities
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
