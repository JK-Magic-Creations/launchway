-- A person may be invited as a maintainer or a developer. The check is widened NOT VALID, so that
-- no lock is held to read every row, and the next file proves it. The build that runs while this file does writes no such role, and judges
-- one it reads by the same catalogue of permissions.
ALTER TABLE kernel.member_invitations DROP CONSTRAINT member_invitations_role_check;
ALTER TABLE kernel.member_invitations ADD CONSTRAINT member_invitations_role_check CHECK (role IN ('owner', 'maintainer', 'developer', 'viewer')) NOT VALID;
