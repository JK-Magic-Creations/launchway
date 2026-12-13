-- What a server holds of what program.sql did on another one.
SELECT 'roles=' || count(*) FROM pg_roles WHERE rolname = 'poisoned';
SELECT 'databases=' || count(*) FROM pg_database WHERE datname = 'poison';
