-- A member may be a maintainer or a developer, between an Owner and a viewer. The check is widened NOT VALID, so that
-- no lock is held to read every row, and the next file proves it. The build that runs while this file does writes no such role, and judges
-- one it reads by the same catalogue of permissions.
ALTER TABLE kernel.members DROP CONSTRAINT members_role_check;
ALTER TABLE kernel.members ADD CONSTRAINT members_role_check CHECK (role IN ('owner', 'maintainer', 'developer', 'viewer')) NOT VALID;
