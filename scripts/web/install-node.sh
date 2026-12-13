#!/bin/sh
# Installs the pinned Node.js into the directory named by the first argument. The archive is downloaded
# over HTTPS and its SHA-256 is compared with the one pinned here before anything is unpacked.
set -eu
dest="${1:?usage: install-node.sh DESTINATION_DIRECTORY}"
version=v26.15.0
case "$(uname -m)" in
x86_64 | amd64)
	arch=x64
	sum=8cca2e7a67e8e7d21ba7929638b18c5ad1c77a3229c1105b687dd1522b7c3fc6
	;;
aarch64 | arm64)
	arch=arm64
	sum=9e5b85bcf94d014fa1790a3215f9d72974ad5832fa9f9b9459fa01d415fd30af
	;;
*)
	echo "install-node: no pinned build for $(uname -m)" >&2
	exit 1
	;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive="$work/node.tar.xz"
curl --fail --silent --show-error --location --proto '=https' \
	"https://nodejs.org/dist/$version/node-$version-linux-$arch.tar.xz" -o "$archive"
echo "$sum  $archive" | sha256sum --check --status || { echo "install-node: checksum mismatch" >&2; exit 1; }
tar -xJf "$archive" -C "$work"
rm -rf "$dest"
mkdir -p "$(dirname "$dest")"
mv "$work/node-$version-linux-$arch" "$dest"
