-- The connection whose word stood behind the member who made a token: the token ends with the member's link and with the connection.
-- The column is no reference, because the row outlives the connection and says why the token ended.
ALTER TABLE kernel.tokens ADD COLUMN connection_id uuid;
COMMENT ON COLUMN kernel.tokens.connection_id IS 'class=operational; note=the provider connection a member had proved who they are through when they made the token, unset for one made after a passkey';
