-- A member may have come by another member's invitation (origin invited). The check is widened NOT VALID, so that no lock is held to read
-- every member, and the next file proves it. The build that runs while this file does writes no such member and reads one without harm.
ALTER TABLE kernel.members DROP CONSTRAINT members_origin_check;
ALTER TABLE kernel.members ADD CONSTRAINT members_origin_check CHECK (origin IN ('first_owner', 'host', 'invited')) NOT VALID;
