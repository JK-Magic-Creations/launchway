#!/bin/sh
# Installs the pinned shellcheck into the directory named by the first argument. The archive is
# downloaded over HTTPS and its SHA-256 is compared with the one pinned here before anything is unpacked.
set -eu
dest="${1:?usage: install-shellcheck.sh DESTINATION_DIRECTORY}"
version=v0.11.0
case "$(uname -m)" in
x86_64 | amd64)
	arch=x86_64
	sum=8c3be12b05d5c177a04c29e3c78ce89ac86f1595681cab149b65b97c4e227198
	;;
aarch64 | arm64)
	arch=aarch64
	sum=12b331c1d2db6b9eb13cfca64306b1b157a86eb69db83023e261eaa7e7c14588
	;;
*)
	echo "install-shellcheck: no pinned build for $(uname -m)" >&2
	exit 1
	;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive="$work/shellcheck.tar.xz"
curl --fail --silent --show-error --location --proto '=https' \
	"https://github.com/koalaman/shellcheck/releases/download/$version/shellcheck-$version.linux.$arch.tar.xz" -o "$archive"
echo "$sum  $archive" | sha256sum --check --status || { echo "install-shellcheck: checksum mismatch" >&2; exit 1; }
tar -xJf "$archive" -C "$work"
mkdir -p "$dest"
install -m 0755 "$work/shellcheck-$version/shellcheck" "$dest/shellcheck"
