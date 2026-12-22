#!/bin/sh
# Sourced by test.sh after the retention checks: each way a restore, a backup or a drill must refuse or survive something that
# went wrong, one section for each.
# shellcheck shell=sh disable=SC2154

# A restore writes the database it looked at, however libpq came by its name.
sql 'create database named' > /dev/null
sh_in "printf '[r]\ndbname=named\n' > /work/restore_service.conf"
check "a restore told its database by a service file checks and writes that one, and no other" sh_in "unset PGDATABASE; PGSERVICEFILE=/work/restore_service.conf PGSERVICE=r sh /opt/backup/restore.sh $(newest) && test \$(psql --no-psqlrc -Atc \"select to_regclass('kernel.schema_migrations') is not null\" named) = t && test \$(psql --no-psqlrc -Atc \"select to_regclass('kernel.schema_migrations') is null\" postgres) = t"
