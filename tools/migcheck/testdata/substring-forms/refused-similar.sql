CREATE INDEX i ON t ((substring(k::text from 'a%' for '#')));
