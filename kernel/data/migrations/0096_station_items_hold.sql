-- How long the Station that works on an item keeps it with no renewal, for an item whose module says so when it is begun (Units.BeginIn),
-- and when the lease was given last (by the claim or by a renewal). Both are null in the rows an earlier build wrote: such an item has the
-- lease every item has.
ALTER TABLE kernel.station_items ADD COLUMN hold_seconds int4;
ALTER TABLE kernel.station_items ADD COLUMN renewed_at timestamptz;
ALTER TABLE kernel.station_items ADD COLUMN claimed_start uuid;

COMMENT ON COLUMN kernel.station_items.hold_seconds IS 'class=operational; note=the length of the lease from the first renewal after the item was begun, when it is not the length every item has';
COMMENT ON COLUMN kernel.station_items.renewed_at IS 'class=operational; note=when the lease was given last, which is when the Station was last heard of about the item';
COMMENT ON COLUMN kernel.station_items.claimed_start IS 'class=operational; note=the id of the run of the Station program that claimed the item, null in a row an earlier build wrote, so that the word that an earlier run ended does not reach what a later one works on';
