#!/bin/sh
# Writes the networks Cloudflare publishes into the chart's one list of them, keeping its head comment. With --check it writes
# nothing and fails when the list differs from what is published. A person runs it: nothing fetches the lists while running.
set -eu

file=$(cd "$(dirname "$0")/../.." && pwd)/deploy/chart/files/cloudflare-networks.txt
new=$(mktemp)
trap 'rm -f "$new"' EXIT

sed -n '/^#/p' "$file" >"$new"
for list in ips-v4 ips-v6; do
	published=$(curl --fail --silent --show-error --proto '=https' --max-time 30 "https://www.cloudflare.com/$list/")
	# Anything that is not a network with a prefix, such as a page of an error, is refused.
	if printf '%s\n' "$published" | grep -Evx '[0-9a-fA-F.:]+/[0-9]+' >/dev/null; then
		echo "cloudflare-networks: $list is not a list of networks" >&2
		exit 1
	fi
	printf '%s\n' "$published" >>"$new"
done

if [ "${1:-}" = --check ]; then
	diff "$file" "$new"
else
	cp "$new" "$file"
fi
