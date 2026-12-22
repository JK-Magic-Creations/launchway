-- The member who made each pool of Stations, as 0079 keeps the maker of a service account: empty means not recorded.
ALTER TABLE kernel.station_pools ADD COLUMN created_by uuid;

COMMENT ON COLUMN kernel.station_pools.created_by IS 'class=operational; note=the member who made the pool, a random id, unset when that was not recorded';
