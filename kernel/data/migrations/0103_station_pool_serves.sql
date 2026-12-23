-- A pool of Stations may say whose work it takes. A pipeline's own pool, chosen by a member who may change the pipeline, was until now the
-- only pool its work ever ran on. A pipeline's file may now name others, and whoever pushes a branch writes that file, so a pool other than
-- the pipeline's own takes its work only when the pool itself lists the pipeline or the repository it reads.
--
--   station_pools.serves          the pipelines and repositories whose work the pool takes; none: the pipelines that chose it as their own
--   station_pools.serves_sources  beside each id of serves, where that pipeline read from when it was listed; empty for a repository
--   station_pools.limited_at      since when the pool takes only what it lists, none for a pool that never did; it stays when the last one
--                                 is taken off the list
--   station_pools.serves_events   what may have started the work (push, manual); none: anything
--
-- All are null, which means none, in every pool that was here before and in one an older build beside this one makes: such a pool serves as
-- every pool did before.
ALTER TABLE kernel.station_pools ADD COLUMN serves uuid[];
ALTER TABLE kernel.station_pools ADD COLUMN serves_sources text[];
ALTER TABLE kernel.station_pools ADD COLUMN limited_at timestamptz;
ALTER TABLE kernel.station_pools ADD COLUMN serves_events text[];

COMMENT ON COLUMN kernel.station_pools.serves IS 'class=operational; note=the ids of the resources whose work the pool takes, none meaning the ones that chose it as their own';
COMMENT ON COLUMN kernel.station_pools.serves_sources IS 'class=operational; note=beside each id of serves, the address, repository link, file and default branch the pipeline had when it was listed';
COMMENT ON COLUMN kernel.station_pools.limited_at IS 'class=operational; note=since when the pool takes only the work of what it lists, none while it takes that of the pipelines that chose it';
COMMENT ON COLUMN kernel.station_pools.serves_events IS 'class=operational; note=codes of what may have started the work the pool takes, none meaning any';
COMMENT ON COLUMN kernel.stations.labels IS 'class=operational; note=capability labels of lower-case letters, digits, dots, underscores, dashes and equals signs, chosen by the Organization';
COMMENT ON COLUMN kernel.station_join_codes.labels IS 'class=operational; note=capability labels of lower-case letters, digits, dots, underscores, dashes and equals signs, chosen by the Organization';
