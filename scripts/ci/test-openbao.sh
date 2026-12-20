#!/bin/sh
# A throwaway OpenBao server (the open fork of HashiCorp Vault) for the test of the Station's Vault reader against a real one. The same
# on a laptop (Podman, or Docker where there is no Podman) and wherever a container can run. It is a dev-mode server: in memory, already
# unsealed, one fixed root token (not a credential of anything), the key-value engine version 2 at secret/. The test mounts version 1,
# AppRole and the policies itself.
#
#   scripts/ci/test-openbao.sh up       start it (waits until it answers) and print its address
#   scripts/ci/test-openbao.sh ensure   print LAUNCHWAY_TEST_OPENBAO when it is set, else start one
#   scripts/ci/test-openbao.sh url      print the address (the server need not run)
#   scripts/ci/test-openbao.sh down     stop and remove it
#
# NAME and PORT name the container and its port on 127.0.0.1. The image is pinned by digest. CONTAINER_ENGINE chooses podman or docker.
set -eu
name=${NAME:-launchway-kernel-test-openbao}
port=${PORT:-55444}
image=${OPENBAO_IMAGE:-quay.io/openbao/openbao:2.7.4@sha256:6e7c059d654591ae0bc342e9d86d7f8e8c63ecc3353d1b7ea9087da302969908}
url="http://127.0.0.1:$port"
engine=${CONTAINER_ENGINE:-}
if [ -z "$engine" ]; then
	if command -v podman > /dev/null 2>&1; then engine=podman; elif command -v docker > /dev/null 2>&1; then engine=docker; fi
fi

up() {
	[ -n "$engine" ] || { echo "test-openbao: needs Podman or Docker" >&2; exit 2; }
	if ! "$engine" inspect "$name" > /dev/null 2>&1; then
		"$engine" run -d --rm --name "$name" -p "127.0.0.1:$port:8200" \
			-e BAO_DEV_ROOT_TOKEN_ID=test-only-root-token -e BAO_DEV_LISTEN_ADDRESS=0.0.0.0:8200 \
			"$image" server -dev > /dev/null
	fi
	i=0
	until "$engine" exec -e BAO_ADDR=http://127.0.0.1:8200 "$name" bao status > /dev/null 2>&1; do
		i=$((i + 1))
		[ "$i" -le 60 ] || { "$engine" logs "$name" >&2; echo "test-openbao: the server did not come up" >&2; exit 1; }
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
	if [ -n "${LAUNCHWAY_TEST_OPENBAO:-}" ]; then echo "$LAUNCHWAY_TEST_OPENBAO"; else up; fi
	;;
down)
	if [ -n "$engine" ] && "$engine" inspect "$name" > /dev/null 2>&1; then
		"$engine" rm -f "$name" > /dev/null
	fi
	;;
*)
	echo "usage: test-openbao.sh up|ensure|url|down" >&2
	exit 2
	;;
esac
