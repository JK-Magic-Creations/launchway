-- The member who issued each join code of a pool of Stations, so that the codes still open end when that member is removed or loses the
-- right to issue them, as their invitations do. Empty means not recorded: the code was issued before this file, or by no member.
ALTER TABLE kernel.station_join_codes ADD COLUMN created_by uuid;

COMMENT ON COLUMN kernel.station_join_codes.created_by IS 'class=operational; note=the member who issued the code, a random id, unset when that was not recorded';
