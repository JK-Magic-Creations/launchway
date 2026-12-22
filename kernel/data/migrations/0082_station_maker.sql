-- The member whose join code each Station joined with, taken from the code when it joins, so that an Owner who removes that member sees
-- the machines they brought. Empty means not recorded: the Station joined before this file, or with a code that has no maker. It is told
-- and never acted on by itself, as a machine of the Organization must not stop because a person left.
ALTER TABLE kernel.stations ADD COLUMN created_by uuid;

COMMENT ON COLUMN kernel.stations.created_by IS 'class=operational; note=the member who issued the code the Station joined with, a random id, unset when that was not recorded';
