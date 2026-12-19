-- A member the host's command makes for an Organization, as its Owner, is made by the owner login, never by the login the server
-- connects as, and once it is made that login alone may change it, remove it, or link a person to it. The member has no passkey and no
-- invitation: it is the way in for a headless first run, and a person is linked to it only by the host (the later set-up of its
-- passkey will use the host's own path or a step-up). This is host provenance: what says "the host made this" must come from the
-- host; a login that is already inside the walls can still do what the walls allow for any other member. This file makes the two
-- functions the refusals run; the file that follows widens the origins a member may have and adds the triggers that run them,
-- because both change what the writes of a build already running do.
CREATE FUNCTION kernel.host_members_owner_only() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $hostmembers$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_roles r ON r.oid = c.relowner
        WHERE c.oid = TG_RELID AND r.rolname = session_user
    ) THEN
        IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN
        IF OLD.origin = 'host' AND NOT EXISTS (SELECT 1 FROM kernel.organizations o WHERE o.id = OLD.org_id AND o.state = 'deleting') THEN
            RAISE EXCEPTION 'a member made by the host is removed only by the owner login, or with its Organization'
                USING ERRCODE = 'insufficient_privilege';
        END IF;
        RETURN OLD;
    END IF;
    IF NEW.origin = 'host' OR (TG_OP = 'UPDATE' AND OLD.origin = 'host') THEN
        RAISE EXCEPTION 'a member made by the host is made and changed only by the owner login'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$hostmembers$;

-- The link of a person to a member. It fails closed: from any login but the owner, a link is made, changed or removed only for a
-- member that this transaction can see and whose origin is not the host. The lookup runs under the wall of the Organization the
-- transaction is bound to, so a transaction bound to another Organization sees no member and is refused, whatever the member is; and
-- a link to a member that does not exist is refused too (a member is always made before its link). The erasure of an Organization
-- that is being deleted removes its links.
CREATE FUNCTION kernel.host_memberships_owner_only() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $hostmemberships$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_roles r ON r.oid = c.relowner
        WHERE c.oid = TG_RELID AND r.rolname = session_user
    ) THEN
        IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' AND EXISTS (SELECT 1 FROM kernel.organizations o WHERE o.id = OLD.organization_id AND o.state = 'deleting') THEN
        RETURN OLD;
    END IF;
    IF (TG_OP IN ('UPDATE', 'DELETE') AND NOT EXISTS (
            SELECT 1 FROM kernel.members m WHERE m.org_id = OLD.organization_id AND m.id = OLD.member_id AND m.origin <> 'host'))
        OR (TG_OP IN ('INSERT', 'UPDATE') AND NOT EXISTS (
            SELECT 1 FROM kernel.members m WHERE m.org_id = NEW.organization_id AND m.id = NEW.member_id AND m.origin <> 'host')) THEN
        RAISE EXCEPTION 'a person is linked to a member only by the owner login, unless the member is visible here and was not made by the host'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END
$hostmemberships$;
