-- The CHECK on the role, widened NOT VALID by the previous file, is proven on every row.
ALTER TABLE kernel.member_invitations VALIDATE CONSTRAINT member_invitations_role_check;
