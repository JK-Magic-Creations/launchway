-- A pool may keep every step it takes from being root in its container, and so from installing packages. Null, the state of every pool
-- until someone who manages Stations says otherwise, allows it where the Station makes it safe.
ALTER TABLE kernel.station_pools ADD COLUMN strict_steps_at timestamptz;

COMMENT ON COLUMN kernel.station_pools.strict_steps_at IS 'class=operational; note=since when the steps the pool takes run with nothing of root, none while they may install packages';
