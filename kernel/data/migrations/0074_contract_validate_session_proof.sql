-- Proves the check the file before added, in a transaction that takes no lock against writes. It is the last removing file of signing in
-- through a provider: no connection is turned on before the ledger of migrations holds it (TurnOnIdentityConnection), because a server of
-- the older build takes a provider's word for a passkey.
ALTER TABLE kernel.person_sessions VALIDATE CONSTRAINT person_sessions_proved_by_check;
