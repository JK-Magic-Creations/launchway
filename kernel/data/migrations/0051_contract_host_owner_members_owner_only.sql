-- A member may now have been made by the host (origin host). The refusals of one made, or changed, from any login but the owner
-- (kernel.host_members_owner_only), and of a link of a person to one (kernel.host_memberships_owner_only), both made by the file
-- before this one, run on every new member, every update and removal of one, and every new, changed and removed link. All of it changes what the writes of a build
-- already running do, so it comes after the rollout of the build that made the functions, in a file of its own. The check is added
-- NOT VALID, so that no lock is held to read every member, and the next file proves it.
ALTER TABLE kernel.members DROP CONSTRAINT members_origin_check;
ALTER TABLE kernel.members ADD CONSTRAINT members_origin_check CHECK (origin IN ('first_owner', 'host')) NOT VALID;

CREATE TRIGGER members_host_owner_only BEFORE INSERT OR UPDATE OR DELETE ON kernel.members
    FOR EACH ROW EXECUTE FUNCTION kernel.host_members_owner_only();

CREATE TRIGGER memberships_host_owner_only BEFORE INSERT OR UPDATE OR DELETE ON kernel.memberships
    FOR EACH ROW EXECUTE FUNCTION kernel.host_memberships_owner_only();
