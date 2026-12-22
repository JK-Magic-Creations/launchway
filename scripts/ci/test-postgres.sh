#!/bin/sh
# A throwaway PostgreSQL server for the tests that need one: the same on a laptop (Podman, or Docker where there is
# no Podman) and in the pipeline, where a service container of the step does the same work.
#
#   scripts/ci/test-postgres.sh up       start it (waits until it accepts logins) and print its address
#   scripts/ci/test-postgres.sh ensure   print LAUNCHWAY_TEST_POSTGRES when it is set (the pipeline's service), else start one
#   scripts/ci/test-postgres.sh url      print the address (the server need not run)
#   scripts/ci/test-postgres.sh down     stop and remove it
#
# The data lives in memory and is never flushed: the server is a throwaway one, and its login is the server's own
# superuser, used only to make the three database logins and the databases the tests run in (internal/testlib). The
# tests themselves connect as the application login. Passwords are checked (scram-sha-256) as on a real server.
# The memory disk holds DISK_SIZE (4g): every change of the migrations leaves a template database behind, so a long run of
# changes to them needs more, or a restart. DISK_SIZE=disk keeps the data on the machine's disk, for a measurement too large
# for memory. NAME and PORT name the container and its port on 127.0.0.1. The image is the one the pipeline's test-postgres service
# uses (.launchway/pipeline.yaml); change them together. CONTAINER_ENGINE chooses podman or docker.
set -eu
name=${NAME:-launchway-kernel-test-postgres}
port=${PORT:-55443}
image=${POSTGRES_IMAGE:-docker.io/library/postgres:17.12-alpine3.23@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5}
url="postgres://launchway:launchway@127.0.0.1:$port/postgres?sslmode=disable"
engine=${CONTAINER_ENGINE:-}
if [ -z "$engine" ]; then
	if command -v podman > /dev/null 2>&1; then engine=podman; elif command -v docker > /dev/null 2>&1; then engine=docker; fi
fi

up() {
	[ -n "$engine" ] || { echo "test-postgres: needs Podman or Docker" >&2; exit 2; }
	if ! "$engine" inspect "$name" > /dev/null 2>&1; then
		store=/var/lib/postgresql/data:rw,size=${DISK_SIZE:-4g}
		if [ "${DISK_SIZE:-}" = disk ]; then store=""; fi
		"$engine" run -d --rm --name "$name" -p "127.0.0.1:$port:5432" ${store:+--tmpfs "$store"} \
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
}

case ${1:-} in
url)
	echo "$url"
	;;
up)
	up
	;;
ensure)
	if [ -n "${LAUNCHWAY_TEST_POSTGRES:-}" ]; then echo "$LAUNCHWAY_TEST_POSTGRES"; else up; fi
	;;
down)
	if [ -n "$engine" ] && "$engine" inspect "$name" > /dev/null 2>&1; then
		"$engine" rm -f "$name" > /dev/null
	fi
	;;
*)
	echo "usage: test-postgres.sh up|ensure|url|down" >&2
	exit 2
	;;
esac
