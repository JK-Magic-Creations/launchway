#!/bin/sh
# A throwaway PostgreSQL server for the tests that run in template mode (internal/testdb, LAUNCHWAY_TEST_DB=template),
# the same one on a laptop (Podman, or Docker where there is no Podman) and on a hosted CI runner.
#
#   scripts/ci/test-postgres.sh up      start it (waits until it accepts logins) and print the address to export
#   scripts/ci/test-postgres.sh url     print the address (the server need not run)
#   scripts/ci/test-postgres.sh down    stop and remove it
#
# The data lives in memory (tmpfs) and is never flushed: the server is a throwaway one. Authentication is by password
# (scram-sha-256) as on a real server, and max_connections is 500. The server's own superuser (launchway) is for the test
# helper's bootstrap only: it makes the two roles the tests run as and the databases (see internal/testdb); the tests
# themselves connect as an application role without superuser rights.
# NAME (default launchway-pg-template) and PORT (default 55433) name the container and its port on 127.0.0.1.
# The image is the one the pipeline's PostgreSQL services use (.launchway/pipeline.yaml, `contract-postgres` and `test-postgres`; the
# latter has the same settings); change them together. CONTAINER_ENGINE (podman or docker) chooses the engine: by default Podman
# when there is one, else Docker; the hosted workflow sets docker.
set -eu
name=${NAME:-launchway-pg-template}
port=${PORT:-55433}
image=${POSTGRES_IMAGE:-docker.io/library/postgres:17.12-alpine3.23@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5}
url="postgres://launchway:launchway@127.0.0.1:$port/postgres?sslmode=disable"
engine=${CONTAINER_ENGINE:-}
if [ -z "$engine" ]; then
	if command -v podman > /dev/null 2>&1; then engine=podman; elif command -v docker > /dev/null 2>&1; then engine=docker; fi
fi
case ${1:-} in
url)
	echo "$url"
	;;
up)
	[ -n "$engine" ] || { echo "test-postgres: needs Podman or Docker" >&2; exit 2; }
	if "$engine" inspect "$name" > /dev/null 2>&1; then
		echo "test-postgres: $name already exists (scripts/ci/test-postgres.sh down removes it)" >&2
	else
		"$engine" run -d --rm --name "$name" -p "127.0.0.1:$port:5432" --tmpfs /var/lib/postgresql/data:rw,size=4g \
			-e POSTGRES_USER=launchway -e POSTGRES_PASSWORD=launchway -e POSTGRES_DB=postgres \
			-e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 \
			"$image" -c max_connections=500 -c fsync=off -c synchronous_commit=off -c full_page_writes=off \
			-c shared_buffers=256MB > /dev/null
	fi
	i=0
	# A real login over TCP: while the image sets itself up its temporary server listens on its socket only.
	until "$engine" exec -e PGPASSWORD=launchway "$name" psql -h 127.0.0.1 -U launchway -d postgres -tAc 'select 1' 2> /dev/null | grep -qx 1; do
		i=$((i + 1))
		[ "$i" -le 120 ] || { "$engine" logs "$name" >&2; echo "test-postgres: the server did not come up" >&2; exit 1; }
		sleep 1
	done
	echo "$url"
	;;
down)
	[ -n "$engine" ] || exit 0
	"$engine" rm -f "$name" > /dev/null 2>&1 || true
	;;
*)
	echo "usage: test-postgres.sh up|url|down" >&2
	exit 2
	;;
esac
