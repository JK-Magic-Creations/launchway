-- Some work can be done by some servers only: the repositories of the platform's Git server are on the disk of one of them. A kind of job
-- says what it needs of the server that runs it, a server says what it has, and a server claims only the jobs it can run. What is needed is
-- a number made of the name the kind gives (kernel/jobs/operate, needCode), as an index of a table that is written all the time holds small
-- values; the servers know the names.
--
--   jobs.needs         what the job needs of the server that runs it; none: any server may run it
--   job_wakes.needs    what the ready job the wake is about needs; none: any server may have to look
--   job_orgs.needs     what the ready jobs of the Organization need that not every server has: the servers that have it visit the
--                      Organization for it, and is_ready goes on to say that any server is to visit it
--   job_servers.has    what the server has; none: a server of an older build, which does not say
--
-- An older build beside this one writes none of them, and reads none: what it leaves is a job any server may claim, which a server that
-- cannot run it marks with what it needs, at no cost to its attempts.
ALTER TABLE kernel.jobs ADD COLUMN needs int4;
ALTER TABLE kernel.job_wakes ADD COLUMN needs int4;
ALTER TABLE kernel.job_orgs ADD COLUMN needs int4[];
ALTER TABLE kernel.job_servers ADD COLUMN has int4[];

COMMENT ON COLUMN kernel.jobs.needs IS 'class=operational; note=what the job needs of the server that runs it, as the number of its name';
COMMENT ON COLUMN kernel.job_wakes.needs IS 'class=operational; note=what the ready job the wake is about needs of the server that runs it';
COMMENT ON COLUMN kernel.job_orgs.needs IS 'class=operational; note=what the ready jobs of the Organization need that not every server has';
COMMENT ON COLUMN kernel.job_servers.has IS 'class=operational; note=what the server has that a job may need, unset for a server that does not say';
