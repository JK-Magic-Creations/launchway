-- The CHECK on the role, widened NOT VALID by the previous file, is proven on every row.
ALTER TABLE kernel.members VALIDATE CONSTRAINT members_role_check;
