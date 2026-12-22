-- When the module that owns an item asked the Station that works on it to stop (Units.StopIn). The Station keeps the item under its fence,
-- so it can still send its log and report, and hears of the stop in the answer to the renewal of its lease. Set once; null for an item
-- that nobody stopped.
ALTER TABLE kernel.station_items ADD COLUMN stopped_at timestamptz;

COMMENT ON COLUMN kernel.station_items.stopped_at IS 'class=operational; note=when the Station that works on the item was asked to stop it';
