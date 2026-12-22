-- Proves the check the file before added, in a transaction that takes no lock against writes.
ALTER TABLE kernel.person_sessions VALIDATE CONSTRAINT person_sessions_proved_by_check;
