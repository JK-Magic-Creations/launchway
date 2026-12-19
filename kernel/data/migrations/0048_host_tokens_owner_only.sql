-- A token the host's command makes for an Organization's Owner is made by the owner login, never by the login the server connects
-- as, and once it is made that login alone may change it or remove it, except to revoke it (an Organization that is being deleted takes its tokens with it). The server's own login can make every other token (a
-- member makes theirs), but a token that says the host made it is the way into an Organization with no person signing in, so what
-- says "the host made this" must come from the host. This is host provenance: a login that is already inside the walls can still do
-- what the walls allow (make a token as a member, revoke one); it cannot make or change what is marked as the host's. This file
-- makes the function the refusal runs; the trigger that runs it is added after the rollout, in the file that follows, because a
-- trigger changes what the writes of a build already running do.
CREATE FUNCTION kernel.host_tokens_owner_only() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $hosttokens$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_roles r ON r.oid = c.relowner
        WHERE c.oid = TG_RELID AND r.rolname = session_user
    ) THEN
        IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.created_by_kind = 'host' THEN
            RAISE EXCEPTION 'a token made by the host is made only by the owner login'
                USING ERRCODE = 'insufficient_privilege';
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN
        -- A token of the host is removed only with its Organization: the erasure of a deleting Organization removes everything it has.
        IF OLD.created_by_kind = 'host' AND NOT EXISTS (SELECT 1 FROM kernel.organizations o WHERE o.id = OLD.org_id AND o.state = 'deleting') THEN
            RAISE EXCEPTION 'a token made by the host is removed only by the owner login, or with its Organization'
                USING ERRCODE = 'insufficient_privilege';
        END IF;
        RETURN OLD;
    END IF;
    -- An update: a token of the host, or one made into one, is changed only in the columns of revocation, and a revocation is not
    -- taken back.
    IF (OLD.created_by_kind = 'host' OR NEW.created_by_kind = 'host') AND (
        (to_jsonb(NEW) - 'revoked_at' - 'revoke_reason') IS DISTINCT FROM (to_jsonb(OLD) - 'revoked_at' - 'revoke_reason')
        OR (OLD.revoked_at IS NOT NULL AND (NEW.revoked_at IS DISTINCT FROM OLD.revoked_at OR NEW.revoke_reason IS DISTINCT FROM OLD.revoke_reason))
    ) THEN
        RAISE EXCEPTION 'a token made by the host is changed only by the owner login, except to revoke it'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$hosttokens$;
