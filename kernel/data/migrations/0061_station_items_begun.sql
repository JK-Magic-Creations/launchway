-- When the module that owns an item began its work: the Station that held it read what to do (Units.BeginIn). Set once. An item that
-- was begun is not handed back, and its holder's revocation fails it as lost at once, for the work may have had effects and must not
-- be run again by another claim. Null until then.
ALTER TABLE kernel.station_items ADD COLUMN begun_at timestamptz;

COMMENT ON COLUMN kernel.station_items.begun_at IS 'class=operational';
