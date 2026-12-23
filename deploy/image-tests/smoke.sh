#!/bin/sh
# The smoke test of the built images, to run BEFORE a rollout: it starts the server image and the Git role image as the users they are built
# to run as, against a database that exists only for the test, with a scratch Git root, and checks that
#   - the program starts (the start refuses a file its user cannot read, in words that name the file, the user, its mode and its owner),
#   - the liveness and the readiness answers are 200 (readiness includes the "files" check of what the program reads at run time),
#   - the Git role starts on an empty volume, as a new installation has it, and makes its storage root,
#   - the Git role clones and pushes a scratch repository through its transport, and a second clone sees the push,
#     and the push did not wait: the job that makes the repository's directory went to the Git role at once (PUSH_WAIT_MS, 3000),
#   - with -t, the Station image runs its git and its git-lfs as its own user, and a clone gets a large file by the commands the Station
#     uses for `large_files: true`.
# It contacts nothing but localhost: rootless podman, containers on the host's loopback, no image is pulled (--pull=never), the database
# is the PostgreSQL image you already hold, and every secret is made here and thrown away. It needs podman, git (2.55.1 or newer), curl and
# openssl or head/od for random bytes. Usage:
#
#   deploy/image-tests/smoke.sh -s SERVER_IMAGE -g GIT_IMAGE [-t STATION_IMAGE] [-p POSTGRES_IMAGE] [-k]
#
# -k keeps the work directory and the containers on a failure, for looking. Exit 0 when every check passed, 1 when one failed, 2 when the
# test could not be set up (a missing tool or image).
set -u

# now_ms is the time in milliseconds (GNU date).
now_ms() { echo $(($(date +%s%N) / 1000000)); }

server_image='' git_image='' station_image='' pg_image=docker.io/library/postgres:17.12-alpine keep=0
while getopts s:g:t:p:k opt; do
	case $opt in
	s) server_image=$OPTARG ;;
	g) git_image=$OPTARG ;;
	t) station_image=$OPTARG ;;
	p) pg_image=$OPTARG ;;
	k) keep=1 ;;
	*) echo "usage: smoke.sh -s SERVER_IMAGE -g GIT_IMAGE [-t STATION_IMAGE] [-p POSTGRES_IMAGE] [-k]" >&2; exit 2 ;;
	esac
done
[ -n "$server_image" ] && [ -n "$git_image" ] || { echo "smoke.sh: -s and -g are required" >&2; exit 2; }
for tool in podman git curl; do
	command -v "$tool" >/dev/null 2>&1 || { echo "smoke.sh: $tool is not installed" >&2; exit 2; }
done
for image in "$server_image" "$git_image" "$pg_image" ${station_image:+"$station_image"}; do
	podman image exists "$image" || { echo "smoke.sh: the image $image is not here, and this test pulls nothing" >&2; exit 2; }
done

# The Station image, first: it needs no server. A large file goes from one repository to a clone of it inside the image, as the image's user,
# with nothing but what the image holds, under the PATH the Station gives git. The clone has the pointer until git-lfs brings the file.
if [ -n "$station_image" ]; then
	# shellcheck disable=SC2016
	large='set -eu
		export HOME=/tmp PATH=/usr/bin:/bin GIT_CONFIG_NOSYSTEM=1 GIT_LFS_SKIP_SMUDGE=1
		git lfs version
		git init -q -b main /tmp/from && cd /tmp/from
		git lfs install --local >/dev/null && git lfs track "*.bin" >/dev/null
		echo "the large file" >big.bin
		git add . && git -c user.name=Smoke -c user.email=smoke@example.invalid commit -q -m first
		git clone -q file:///tmp/from /tmp/to && cd /tmp/to
		read -r line <big.bin; [ "$line" = "version https://git-lfs.github.com/spec/v1" ] || { echo "the clone holds no pointer: $line"; exit 1; }
		git lfs install --local --skip-repo >/dev/null && git lfs pull
		read -r line <big.bin; [ "$line" = "the large file" ] || { echo "git lfs pull did not bring the file: $line"; exit 1; }'
	if said=$(podman run --rm --pull=never --network none --read-only --tmpfs /tmp --cap-drop=all --security-opt no-new-privileges --entrypoint /bin/sh "$station_image" -c "$large" 2>&1); then
		echo "ok   the Station image brings the large files of a clone ($(echo "$said" | head -1))"
	else
		printf '%s\n' "$said" | tail -5 >&2
		echo "FAIL the Station image does not bring the large files of a clone" >&2
		exit 1
	fi
fi

# The user the images run as, read from the image, so a rebuilt image with another user is tested as that one.
user=$(podman image inspect --format '{{.Config.User}}' "$server_image")
uid=${user%%:*} gid=${user#*:}
case $uid in '' | *[!0-9]*) echo "smoke.sh: the server image does not name a numeric user (got '$user')" >&2; exit 2 ;; esac
[ "$uid" != 0 ] || { echo "smoke.sh: the server image runs as root" >&2; exit 1; }
[ -n "$gid" ] && [ "$gid" != "$user" ] || gid=$uid

work=$(mktemp -d "${TMPDIR:-$HOME/.cache}/image-smoke.XXXXXX")
suffix=$(basename "$work" | tr -c 'a-z0-9\n' '-' | tr '[:upper:]' '[:lower:]')
names="smoke-pg-$suffix smoke-server-$suffix smoke-git-$suffix smoke-gitfresh-$suffix"
failed=0

cleanup() {
	if [ "$failed" != 0 ] && [ "$keep" = 1 ]; then
		echo "smoke.sh: kept $work and the containers $names" >&2
		return
	fi
	# shellcheck disable=SC2086
	podman rm -f -v $names >/dev/null 2>&1
	chmod -R u+rwX "$work" 2>/dev/null
	rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

fail() { echo "FAIL $*" >&2; failed=1; }
ok() { echo "ok   $*"; }

# A port the kernel hands out and nobody holds at this moment.
freeport() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
random() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

# The Git volume is mounted at /data/git as the chart mounts its volume at /var/lib/launchway/git, and the storage root is the directory
# "root" below it (-git-root /data/git/root). A new installation's volume has no root: the chart's volume is given to the pod's group
# (fsGroup, setgid, group read, write and search), so the volume's own directory is 2770 (here owned by the host user, which
# --userns=keep-id maps to the image's user) and the program makes "root" in it, mode 0700. The volume is made empty, so the first Git
# start is the first start of a new installation; the next start is a restart on the root it made.
# What this cannot model: in Kubernetes the volume's directory is usually owned by root, and the pod writes to it through the group bits
# that fsGroup gives it. Here the directory belongs to the user that runs the program, so the group-write path and the kubelet's change of
# the volume's ownership are not exercised by this test.
mkdir -p "$work/secrets" "$work/blobs" "$work/client"
mkdir -m 2770 "$work/gitroot"
chmod 700 "$work" "$work/secrets"
pgpass=$(random 12)
pgport=$(freeport)
orgslug=acme

# The throwaway database: four logins that are not superusers, as the install guide asks.
podman run -d --pull=never --name "smoke-pg-$suffix" --network host -e POSTGRES_PASSWORD="$pgpass" -e PGPORT="$pgport" \
	"$pg_image" -c fsync=off -c port="$pgport" -c listen_addresses=127.0.0.1 >/dev/null || { echo "smoke.sh: the database did not start" >&2; exit 2; }
i=0
until podman exec "smoke-pg-$suffix" pg_isready -q -h 127.0.0.1 -p "$pgport" -U postgres 2>/dev/null; do
	i=$((i + 1))
	[ "$i" -lt 60 ] || { echo "smoke.sh: the database did not become ready" >&2; exit 2; }
	sleep 1
done
sleep 1
psql() { podman exec -i "smoke-pg-$suffix" psql -q -h 127.0.0.1 -p "$pgport" -U postgres "$@"; }
logins="lw_owner lw_app lw_read lw_erase"
for l in $logins; do
	noinherit=
	[ "$l" = lw_erase ] && noinherit=NOINHERIT
	psql -d postgres -c "CREATE ROLE $l LOGIN PASSWORD '$l-$pgpass' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS $noinherit" >/dev/null || { echo "smoke.sh: cannot make the login $l" >&2; exit 2; }
done
psql -d postgres -c "CREATE DATABASE launchway OWNER lw_owner" >/dev/null || { echo "smoke.sh: cannot make the database" >&2; exit 2; }
podman run --rm --pull=never "$server_image" database-script -owner-login lw_owner -app-login lw_app -read-login lw_read -erase-login lw_erase |
	psql -d launchway -v ON_ERROR_STOP=1 >/dev/null || { echo "smoke.sh: the database scripts did not run" >&2; exit 2; }

dburl() { echo "postgres://$1:$1-$pgpass@127.0.0.1:$pgport/launchway?sslmode=disable"; }
umask 077
dburl lw_owner >"$work/secrets/owner"
dburl lw_app >"$work/secrets/db"
dburl lw_erase >"$work/secrets/erase"
random 32 >"$work/secrets/cursor"
printf '{"keys": {"primary": "%s"}}\n' "$(random 32)" >"$work/secrets/keyring"
chmod -R go-rwx "$work/secrets"

# Every container runs as the image's own user: --userns=keep-id maps the host user to it, so the files made here are that user's.
runflags="--pull=never --network host --security-opt label=disable --userns=keep-id:uid=$uid,gid=$gid --read-only --cap-drop=all --security-opt no-new-privileges"
mounts="-v $work/secrets:/run/keys:ro -v $work/blobs:/data/blobs -v $work/gitroot:/data/git"
common="-database-url-file /run/keys/db -erase-database-url-file /run/keys/erase -erase-login lw_erase -cursor-key-file /run/keys/cursor -keyring-file /run/keys/keyring -key-ref primary -public-origin https://launchway.example.com -blob-dir /data/blobs -drain 0s -trusted-proxies 127.0.0.0/8"
imagefiles="-web-dir /srv/web -web-headers-file /srv/headers/security-headers.json"

# shellcheck disable=SC2086
podman run --rm $runflags $mounts "$server_image" migrate -owner-database-url-file /run/keys/owner -owner-login lw_owner -app-login lw_app -read-login lw_read -erase-login lw_erase >"$work/migrate.log" 2>&1 ||
	{ cat "$work/migrate.log" >&2; fail "the image's migrate did not run as its user"; exit 1; }
ok "migrate runs as uid $uid"

# start NAME IMAGE LISTEN-PORT ARGS...: the program, as its user, with its API on the port; waits for the liveness answer.
start() {
	name=$1 image=$2 port=$3
	shift 3
	# shellcheck disable=SC2086
	podman run -d $runflags $mounts --name "$name-$suffix" --tmpfs /tmp "$image" -listen "127.0.0.1:$port" $common $imagefiles "$@" >/dev/null || return 1
	n=0
	while [ "$n" -lt 40 ]; do
		[ "$(podman inspect --format '{{.State.Running}}' "$name-$suffix" 2>/dev/null)" = true ] || return 2
		[ "$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/v1/health")" = 200 ] && return 0
		n=$((n + 1))
		sleep 1
	done
	return 3
}

http_code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }

# checkrole NAME IMAGE PORT ARGS...: the liveness and the readiness of one image.
checkrole() {
	name=$1 image=$2 port=$3
	shift 3
	start "$name" "$image" "$port" "$@"
	case $? in
	0) ;;
	*) podman logs "$name-$suffix" 2>&1 | tail -20 >&2; fail "$name: the program did not start and answer as uid $uid ($image)"; return 1 ;;
	esac
	ok "$name: starts and answers /v1/health as uid $uid"
	n=0
	while [ "$n" -lt 30 ] && [ "$(http_code "http://127.0.0.1:$port/v1/ready")" != 200 ]; do n=$((n + 1)); sleep 1; done
	if [ "$(http_code "http://127.0.0.1:$port/v1/ready")" = 200 ]; then ok "$name: /v1/ready is 200"; else podman logs "$name-$suffix" 2>&1 | tail -20 >&2; fail "$name: /v1/ready is not 200"; return 1; fi
}

serverport=$(freeport)
checkrole smoke-server "$server_image" "$serverport" || { exit 1; }
gitargs="-git-binary /usr/bin/git -git-public-url https://git.example.com"
# The first start on the empty volume (the root inherits the volume's setgid bit, so the mode is 700 or 2700): the Git role starts with no root, and the root is there afterwards, an ordinary 0700 directory.
freshapi=$(freeport)
freshport=$(freeport)
# shellcheck disable=SC2086
checkrole smoke-gitfresh "$git_image" "$freshapi" -git-listen "127.0.0.1:$freshport" -git-root /data/git/root $gitargs || exit 1
if [ -d "$work/gitroot/root" ] && { find "$work/gitroot/root" -prune -perm 0700 | grep -q . || find "$work/gitroot/root" -prune -perm 2700 | grep -q .; }; then ok "smoke-gitfresh: the root of an empty volume was made, mode 0700"; else fail "smoke-gitfresh: the root of an empty volume is not a 0700 directory"; exit 1; fi
podman rm -f "smoke-gitfresh-$suffix" >/dev/null 2>&1
# The restart on the root it made is the case below.
gitapi=$(freeport)
gitport=$(freeport)
# shellcheck disable=SC2086
checkrole smoke-git "$git_image" "$gitapi" -git-listen "127.0.0.1:$gitport" -git-root /data/git/root $gitargs || exit 1

# The Organization and its token, made as the owner login from a pod's own image, then a repository, a push and a clone.
# shellcheck disable=SC2086
token=$(podman run --rm $runflags $mounts "$server_image" create-organization -owner-database-url-file /run/keys/owner -owner-login lw_owner \
	-slug "$orgslug" -name Smoke -reason "image smoke test" -keyring-file /run/keys/keyring -key-ref primary -public-origin https://launchway.example.com 2>"$work/org.err" | tail -1)
case $token in lwp_*) ;; *) cat "$work/org.err" >&2; fail "no Organization was made"; exit 1 ;; esac
code=$(curl -s -o "$work/repo.out" -w '%{http_code}' -X POST "http://127.0.0.1:$gitapi/v1/organizations/$orgslug/git/repositories" \
	-H "Authorization: Bearer $token" -H 'Content-Type: application/json' -H 'Idempotency-Key: smoke-repository-1' -d '{"name":"scratch"}')
[ "$code" = 201 ] || { cat "$work/repo.out" >&2; fail "a repository was not made ($code)"; exit 1; }
made_at=$(now_ms)
ok "a scratch repository is made"

# The client is the host's Git, with nothing of the host's configuration; the transport sits behind a TLS terminator in a deployment, so
# the request carries the header that terminator sets, which the server believes only from its trusted proxies.
g() { dir=$1; shift; (cd "$dir" && HOME="$work/client" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0 GIT_ASKPASS=/bin/false \
	git -c protocol.version=2 -c user.name=Smoke -c user.email=smoke@example.invalid -c init.defaultBranch=main \
	-c "http.extraHeader=Authorization: Bearer $token" -c "http.extraHeader=X-Forwarded-Proto: https" "$@"); }
remote="http://127.0.0.1:$gitport/$orgslug/scratch.git"
mkdir -p "$work/a" "$work/b"
if ! { g "$work/a" init -q . && echo smoke >"$work/a/README" && g "$work/a" add README && g "$work/a" commit -q -m first; }; then
	fail "the scratch working copy"
	exit 1
fi
# The directory of a new repository is made by a job a moment after the record, so the first answer may be "not found". The server and the
# Git role share one queue and only the role has the disk, so how long the push waited says whether the job went to the right one at once:
# more than PUSH_WAIT_MS is a failure. The wait counts from the answer that the repository is made.
push_wait_ms=${PUSH_WAIT_MS:-3000}
until g "$work/a" push -q "$remote" main >"$work/push.log" 2>&1; do
	waited=$(($(now_ms) - made_at))
	if [ "$waited" -ge 40000 ]; then cat "$work/push.log" >&2; fail "the push was refused for $waited ms after the repository was made"; exit 1; fi
	sleep 0.1
done
waited=$(($(now_ms) - made_at))
if [ "$waited" -le "$push_wait_ms" ]; then
	ok "a push over the transport ($waited ms after the repository was made)"
else
	fail "the push to a new repository waited $waited ms, more than $push_wait_ms: did the job that makes its directory go to a server with no disk?"
fi
if g "$work/b" clone -q "$remote" clone >"$work/clone.log" 2>&1 && [ "$(cat "$work/b/clone/README")" = smoke ]; then ok "a clone sees the push"; else cat "$work/clone.log" >&2; fail "the clone"; exit 1; fi

# The script ends on this test, so its status is 0 when nothing failed and 1 otherwise (failed is only ever 0 or 1).
[ "$failed" = 0 ] && echo "image smoke test passed"
