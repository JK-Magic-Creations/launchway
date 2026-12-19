-- The refusal of a token made by the host, from any login but the owner, and of any change of one but its revocation
-- (kernel.host_tokens_owner_only, made by the file before this one) runs on every new token, every update of one and every removal of one. A trigger
-- changes what the writes of a build already running do, so it is added after the rollout of the build that made the function, in a
-- file of its own.
CREATE TRIGGER tokens_host_owner_only BEFORE INSERT OR UPDATE OR DELETE ON kernel.tokens
    FOR EACH ROW EXECUTE FUNCTION kernel.host_tokens_owner_only();
