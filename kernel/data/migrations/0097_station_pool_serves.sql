-- A pool of Stations may say whose work it takes. A pipeline's own pool, chosen by a member who may change the pipeline, was until now the
-- only pool its work ever ran on. A pipeline's file may now name others, and whoever pushes a branch writes that file, so a pool other than
-- the pipeline's own takes its work only when the pool itself lists the pipeline or the repository it reads.
--
--   station_pools.serves          the pipelines and repositories whose work the pool takes; none: the pipelines that chose it as their own
--   station_pools.serves_events   what may have started the work (push, manual); none: anything
--
-- An older build beside this one writes neither and reads neither: a pool it makes serves as every pool did before.
ALTER TABLE kernel.station_pools ADD COLUMN serves uuid[] NOT NULL DEFAULT '{}';
ALTER TABLE kernel.station_pools ADD COLUMN serves_events text[] NOT NULL DEFAULT '{}';

COMMENT ON COLUMN kernel.station_pools.serves IS 'class=operational; note=the ids of the resources whose work the pool takes, none meaning the ones that chose it as their own';
COMMENT ON COLUMN kernel.station_pools.serves_events IS 'class=operational; note=codes of what may have started the work the pool takes, none meaning any';
COMMENT ON COLUMN kernel.stations.labels IS 'class=operational; note=capability labels of lower-case letters, digits, dots, underscores, dashes and equals signs, chosen by the Organization';
COMMENT ON COLUMN kernel.station_join_codes.labels IS 'class=operational; note=capability labels of lower-case letters, digits, dots, underscores, dashes and equals signs, chosen by the Organization';
