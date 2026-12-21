#!/bin/sh
# The test of the smoke test: it must fail on an image whose files its own user cannot read. This builds, from the images you give, two
# images that differ from them in one way each (the headers file, then the front page of the web application, made with mode 000 in a
# new layer, as a build host with a restrictive umask makes them), runs smoke.sh on each and requires it to fail, naming the file. It
# then runs smoke.sh on the images as they are and requires it to pass, so a smoke test that fails everything does not pass this one.
# Same needs and the same promise as smoke.sh: localhost only, rootless podman, nothing pulled (a build FROM a local image).
#
#   deploy/image-tests/selftest.sh -s SERVER_IMAGE -g GIT_IMAGE [-p POSTGRES_IMAGE]
set -u
here=$(cd "$(dirname "$0")" && pwd)
server_image='' git_image='' pg=''
while getopts s:g:p: opt; do
	case $opt in
	s) server_image=$OPTARG ;;
	g) git_image=$OPTARG ;;
	p) pg="-p $OPTARG" ;;
	*) echo "usage: selftest.sh -s SERVER_IMAGE -g GIT_IMAGE [-p POSTGRES_IMAGE]" >&2; exit 2 ;;
	esac
done
[ -n "$server_image" ] && [ -n "$git_image" ] || { echo "selftest.sh: -s and -g are required" >&2; exit 2; }
work=$(mktemp -d "${TMPDIR:-$HOME/.cache}/image-selftest.XXXXXX")
tag=smoke-selftest-$(basename "$work" | tr -c 'a-z0-9\n' '-' | tr '[:upper:]' '[:lower:]')
cleanup() {
	podman rmi -f "$tag-server-headers" "$tag-git-headers" "$tag-server-web" "$tag-git-web" >/dev/null 2>&1
	rm -rf "$work"
}
trap cleanup EXIT
status=0

# derived BASE FILE TAG: BASE with FILE made unreadable (mode 000), everything else, the user and the command included, as it was.
derived() {
	printf 'FROM %s AS base\nFROM %s\nCOPY --from=base --chmod=000 %s %s\n' "$1" "$1" "$2" "$2" >"$work/Containerfile"
	podman build -q --pull=never -f "$work/Containerfile" -t "$3" "$work" >/dev/null || { echo "selftest.sh: the image $3 was not built" >&2; exit 2; }
}

for file in headers web; do
	case $file in
	headers) path=/srv/headers/security-headers.json ;;
	web) path=/srv/web/index.html ;;
	esac
	derived "$server_image" "$path" "$tag-server-$file"
	derived "$git_image" "$path" "$tag-git-$file"
	# shellcheck disable=SC2086
	out=$(sh "$here/smoke.sh" -s "$tag-server-$file" -g "$tag-git-$file" $pg 2>&1)
	code=$?
	if [ "$code" = 1 ] && printf '%s' "$out" | grep -q "the program did not start"; then
		echo "ok   an image whose $path is unreadable fails the smoke test"
		printf '%s\n' "$out" | grep -E "permission denied|cannot be used by uid" | head -2
	else
		echo "FAIL an image whose $path is unreadable passed the smoke test, or failed for another reason (exit $code):" >&2
		printf '%s\n' "$out" | tail -8 >&2
		status=1
	fi
done

# shellcheck disable=SC2086
if sh "$here/smoke.sh" -s "$server_image" -g "$git_image" $pg >"$work/good.log" 2>&1; then
	echo "ok   the images as they are pass the smoke test"
else
	echo "FAIL the images as they are fail the smoke test:" >&2
	tail -8 "$work/good.log" >&2
	status=1
fi
# The script ends on this test, so its status is 0 when nothing failed and 1 otherwise (status is only ever 0 or 1).
[ "$status" = 0 ]
