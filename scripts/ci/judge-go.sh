#!/bin/sh
# The judge in Go (tools/judge), built from the base commit and never from this checkout: the base is exported from
# Git into a new directory, the judge is built there, and the binary judges this checkout against the base.
#
# The build takes nothing from the user's Go set-up. Its toolchain is the release the base pins, checked before it
# builds anything: the host's Go when a copy of its tree has the pinned tree hash, otherwise the official archive in
# the judge's archive directory, which must have the pinned archive hash and unpack to the pinned tree. It runs with
# an empty environment but for a fixed PATH: no GOFLAGS, no go.env (GOENV=off), no go.work (GOWORK=off), no other
# toolchain (GOTOOLCHAIN=local), no cgo, and new build and module caches of its own. Modules come from the download
# cache as a read-only proxy (LAUNCHWAY_JUDGE_PROXY, by default the user's), checked against the base's go.sum, and
# go.mod is never changed (-mod=readonly).
#
# It runs in a transient scope of the user's systemd, delegated to the user, whose cgroup it takes for the limits of
# each sandbox (-cgroup self). LAUNCHWAY_JUDGE_POSTGRES names the root file system of the pinned PostgreSQL image, for
# a tree with database tests.
set -eu
base="${1:?usage: judge-go.sh BASE_REF}"
die() {
	echo "judge-go: $*" >&2
	exit 1
}
# Every program the script runs comes from the system's directories, never from the caller's PATH, in front of which
# make puts the checkout's own bin/tools/bin. The caller's PATH only finds the host's Go, which is used only when a
# copy of its tree has the pinned hash.
caller_path="$PATH"
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH
for program in git tar mktemp find sort xargs sha256sum cut awk uname readlink dirname cp chmod rm mkdir mv env systemd-run; do
	command -v "$program" >/dev/null 2>&1 || die "$program is not in the system's directories ($PATH)"
done
archives="${XDG_CACHE_HOME:-$HOME/.cache}/launchway-judge/toolchain-dl"
proxy="${LAUNCHWAY_JUDGE_PROXY:-$HOME/go/pkg/mod/cache/download}"
build="$(mktemp -d)"
trap 'chmod -R u+w "$build" 2>/dev/null; rm -rf "$build"' EXIT
mkdir "$build/src" "$build/home"
git archive --format=tar "$base" | tar -x -C "$build/src"

# The hash over the content of every file of a Go tree, as tools/toolchain.pins records it.
tree_hash() {
	(cd "$1" && { find . -type f -print0 | LC_ALL=C sort -z | xargs -0 -n200 sha256sum; find . -type l -printf '%p -> %l\n' | LC_ALL=C sort; } | LC_ALL=C sort | sha256sum | cut -d' ' -f1)
}
release="go$(awk '$1 == "go" { print $2; exit }' "$build/src/go.mod")"
case "$(uname -s)/$(uname -m)" in
Linux/x86_64) platform=linux/amd64 ;;
Linux/aarch64 | Linux/arm64) platform=linux/arm64 ;;
*) die "no pinned Go toolchain for $(uname -s)/$(uname -m)" ;;
esac
pin="$(awk -v r="$release" -v p="$platform" '$1 == r && $2 == p { print $3 " " $4; exit }' "$build/src/tools/toolchain.pins")"
[ -n "$pin" ] || die "tools/toolchain.pins of $base has no line for $release on $platform"
archive_hash="${pin% *}"
tree_pin="${pin#* }"
goroot="$build/goroot"
host=""
if go="$(PATH="$caller_path" command -v go 2>/dev/null)" && go="$(readlink -f "$go")"; then
	host="$(dirname "$(dirname "$go")")"
fi
if [ -z "$host" ] || ! cp -a "$host" "$goroot" 2>/dev/null || [ "$(tree_hash "$goroot")" != "$tree_pin" ]; then
	if [ -d "$goroot" ]; then
		chmod -R u+w "$goroot"
		rm -rf "$goroot"
	fi
	name="$release.$(printf '%s' "$platform" | tr / -).tar.gz"
	[ -f "$archives/$name" ] || die "the host's Go is not the pinned $release and $archives/$name is not there: fetch https://go.dev/dl/$name into it (it is checked against tools/toolchain.pins)"
	[ "$(sha256sum "$archives/$name" | cut -d' ' -f1)" = "$archive_hash" ] || die "$archives/$name does not have the hash tools/toolchain.pins pins"
	mkdir "$build/unpack"
	tar -xzf "$archives/$name" -C "$build/unpack"
	mv "$build/unpack/go" "$goroot"
	[ "$(tree_hash "$goroot")" = "$tree_pin" ] || die "the unpacked $release does not have the pinned tree hash"
fi
chmod -R a-w "$goroot"
(cd "$build/src" && env -i PATH="$goroot/bin:/usr/bin:/bin" HOME="$build/home" GOROOT="$goroot" GOTOOLCHAIN=local \
	GOENV=off GOWORK=off GOFLAGS=-mod=readonly CGO_ENABLED=0 GOCACHE="$build/gocache" GOMODCACHE="$build/gomod" \
	GOPATH="$build/gopath" GOPROXY="file://$proxy" \
	"$goroot/bin/go" build -trimpath -o "$build/judge" ./tools/judge/cmd)
set -- -cgroup self -goroot "$goroot"
if [ -n "${LAUNCHWAY_JUDGE_POSTGRES:-}" ]; then
	set -- "$@" -postgres "$LAUNCHWAY_JUDGE_POSTGRES"
fi
status=0
systemd-run --user --scope --quiet -p Delegate=yes -- "$build/judge" "$@" "$base" || status=$?
exit "$status"
