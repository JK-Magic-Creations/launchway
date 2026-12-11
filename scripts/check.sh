#!/bin/sh
# Runs the gates named on the command line, one at a time, each as `make GATE`,
# and prints how long each took. Every gate runs even when an earlier one failed,
# so one run shows everything that is wrong. The exit status is non-zero if any
# gate failed. `make check` calls this with the whole list.
set -u
failed=""
summary=""
total_start=$(date +%s)
for gate in "$@"; do
	echo "== $gate"
	start=$(date +%s)
	if make --no-print-directory "$gate"; then
		status="ok"
	else
		status="FAILED"
		failed="$failed $gate"
	fi
	took=$(($(date +%s) - start))
	summary="$summary
$(printf '%-12s %-7s %4ds' "$gate" "$status" "$took")"
done
total=$(($(date +%s) - total_start))
echo
echo "gate         result  time"
echo "$summary" | sed '1{/^$/d}'
printf '%-12s %-7s %4ds\n' "total" "" "$total"
if [ -n "$failed" ]; then
	echo "make check: FAILED:$failed" >&2
	exit 1
fi
echo "make check: every gate passed"
