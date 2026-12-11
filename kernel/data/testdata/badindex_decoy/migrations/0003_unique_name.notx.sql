-- INDEX CONCURRENTLY decoy ON probe.things
CREATE UNIQUE INDEX CONCURRENTLY things_name_key ON probe.things (name);
