-- Validates the check on why a token ended, which the file before it added unvalidated.
ALTER TABLE kernel.tokens VALIDATE CONSTRAINT tokens_revoke_check;
