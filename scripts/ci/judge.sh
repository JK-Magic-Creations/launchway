#!/bin/sh
# The judge. A change is judged by the gates of the branch it targets, never by its own.
#
#   judge.sh BASE_REF     BASE_REF is refs/remotes/<remote>/main (the pipeline) or refs/heads/main (make judge)
#
# What it does:
#  1. Refuses to run on a history it cannot trust: a shallow clone, replace refs, grafts, uncommitted changes,
#     a base that is not main, or a base tip that is not an ancestor of HEAD (rebase first).
#  2. Builds a scratch tree: the PROTECTED files (quality/rules.json, "protected") exactly as the base has them,
#     plus every other file as the change has it. Files come from `git read-tree` and `git checkout-index`,
#     never `git archive`, with attributes, filters and line-ending conversion off.
#  3. Runs the base's own `make check` in that tree with a clean environment (env -i and a short list of
#     variables, SHELL and MAKEFLAGS fixed on the command line, nothing sourced from the change). That result
#     is the verdict.
#  4. When the change touches a protected path (or this is the bootstrap, the merge that introduces the judge):
#     runs the change's own `make check` too, prints the semantic comparison of the gate files as information
#     only, lists the protected paths, writes bin/judge-summary.json and exits with status 3.
#
# Exit status: 0 the verdict is pass and no protected path changed; 1 the verdict is fail or something could
# not be trusted; 3 the verdict is pass and the owner's approval is required (protected paths changed).
# The pipeline file and this script must be taken from the target branch by the build platform, and a change to a
# protected path must need the owner's approval there: see docs/gates.md.
set -eu

unset SSH_ASKPASS GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES \
	GIT_COMMON_DIR GIT_NAMESPACE GIT_CEILING_DIRECTORIES GIT_CONFIG GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never
export GIT_NO_REPLACE_OBJECTS=1 GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_ATTR_NOSYSTEM=1

die() {
	echo "judge: $*" >&2
	exit 1
}

# Every git command here ignores attributes, filters and conversions.
g() {
	git -c core.attributesFile=/dev/null -c core.autocrlf=false -c core.eol=lf -c core.safecrlf=false \
		-c core.fsmonitor=false -c core.hooksPath=/dev/null "$@"
}

[ $# -eq 1 ] || die "usage: judge.sh refs/remotes/<remote>/main | refs/heads/main"
case "$1" in
refs/heads/main | refs/remotes/*/main) ;;
*) die "the base must be refs/heads/main or refs/remotes/<remote>/main, not $1" ;;
esac
baseref="$1"

root="$(g rev-parse --show-toplevel)"
gitdir="$(g rev-parse --absolute-git-dir)"
cd "$root"

# ---- 1. history that can be trusted ---------------------------------------------------------------------------
[ "$(g rev-parse --is-shallow-repository)" = false ] || die "this checkout is shallow; fetch the full history"
[ -z "$(g for-each-ref refs/replace)" ] || die "replace refs exist; they can rewrite history, so the judge refuses them"
for grafts in "$gitdir/info/grafts" "$(g rev-parse --git-common-dir)/info/grafts"; do
	[ ! -e "$grafts" ] || die "a grafts file exists; it can rewrite history, so the judge refuses it"
done
[ -z "$(g status --porcelain --untracked-files=no)" ] || die "uncommitted changes: the judge judges the committed HEAD, so commit first"
base="$(g rev-parse --verify --quiet "$baseref^{commit}")" || die "$baseref does not resolve: fetch the target branch first"
head="$(g rev-parse --verify --quiet 'HEAD^{commit}')" || die "HEAD does not resolve"
g merge-base --is-ancestor "$base" "$head" || die "the tip of $baseref is not an ancestor of HEAD: rebase on it first"

bootstrap=no
if ! g cat-file -e "$base:scripts/ci/judge.sh" 2>/dev/null; then
	bootstrap=yes
	echo "judge: BOOTSTRAP: $baseref has no judge, so this change introduces it and only the owner can approve it"
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT HUP INT TERM
mkdir -p "$work/tmp" "$work/home" "$work/verdict" "$work/own"

# ---- the protected set: the base's list (the change's own only in the bootstrap) ------------------------------
rulesrev="$base"
[ "$bootstrap" = no ] || rulesrev="$head"
g show "$rulesrev:quality/rules.json" | sed -n '/^  "protected": \[$/,/^  \]/p' | sed -n 's/^    "\([^",\\]*\)",\{0,1\}$/\1/p' >"$work/protected.txt"
[ -s "$work/protected.txt" ] || die "quality/rules.json of the base lists no protected paths"

# select protected|other: filters index lines (mode sha stage TAB path) by the protected list. An entry that ends
# in / is a directory; any other entry is one file.
select_paths() {
	awk -v want="$1" -v list="$work/protected.txt" '
		BEGIN { while ((getline line < list) > 0) entries[++n] = line }
		{
			path = substr($0, index($0, "\t") + 1)
			hit = 0
			for (i = 1; i <= n; i++) {
				e = entries[i]
				if (substr(e, length(e)) == "/") { if (substr(path, 1, length(e)) == e) hit = 1 }
				else if (path == e) hit = 1
			}
			if ((want == "protected") == hit) print
		}'
}
index_lines() { GIT_INDEX_FILE="$1" g ls-files -s -z | tr '\0' '\n'; }

GIT_INDEX_FILE="$work/ibase" g read-tree "$base"
GIT_INDEX_FILE="$work/ihead" g read-tree "$head"
[ "$(GIT_INDEX_FILE="$work/ihead" g ls-files -z | tr -cd '\n' | wc -c)" -eq 0 ] || die "a path contains a newline"

# ---- changed protected paths (informational, and the reason for the approval) -------------------------------------
index_lines "$work/ibase" | select_paths protected | cut -f2- | sort >"$work/base-protected.txt"
index_lines "$work/ihead" | select_paths protected | cut -f2- | sort >"$work/head-protected.txt"
: >"$work/changed.txt"
sort -u "$work/base-protected.txt" "$work/head-protected.txt" | while IFS= read -r path; do
	a="$(g rev-parse --quiet --verify "$base:$path" 2>/dev/null || echo none)"
	b="$(g rev-parse --quiet --verify "$head:$path" 2>/dev/null || echo none)"
	[ "$a" = "$b" ] || echo "$path" >>"$work/changed.txt"
done
modlines() { g show "$1:go.mod" | awk '/^(go|toolchain|tool)([ \t(]|$)/'; }
if [ "$(modlines "$base")" != "$(modlines "$head")" ]; then
	echo "go.mod (go, toolchain or tool lines)" >>"$work/changed.txt"
fi
sort -u -o "$work/changed.txt" "$work/changed.txt"

# ---- environment of every run ---------------------------------------------------------------------------------
gocache="$(go env GOCACHE)"
gomodcache="$(go env GOMODCACHE)"
gobin="$(command -v go)" || die "go is not installed"
cache="${HOME:-$work}/.cache/launchway-judge"
mkdir -p "$cache/tools-base" "$cache/tools-change"

# make_check DIR TOOLS: the gates of DIR, in a clean environment. Only the variables named here exist.
make_check() {
	(
		cd "$1"
		mkdir -p bin
		ln -s "$2" bin/tools
		set -- "PATH=$(dirname "$gobin"):/usr/local/bin:/usr/bin:/bin" "HOME=$work/home" "TMPDIR=$work/tmp" "GOTMPDIR=$work/tmp" \
			"GOCACHE=$gocache" "GOMODCACHE=$gomodcache" "GOFLAGS=-modcacherw" "LC_ALL=C.UTF-8" \
			"GIT_CONFIG_NOSYSTEM=1" "GIT_CONFIG_GLOBAL=/dev/null"
		[ -z "${GOPROXY+set}" ] || set -- "$@" "GOPROXY=$GOPROXY"
		[ -z "${GOSUMDB+set}" ] || set -- "$@" "GOSUMDB=$GOSUMDB"
		[ -z "${GOTOOLCHAIN+set}" ] || set -- "$@" "GOTOOLCHAIN=$GOTOOLCHAIN"
		[ -z "${HTTP_PROXY+set}" ] || set -- "$@" "HTTP_PROXY=$HTTP_PROXY"
		[ -z "${HTTPS_PROXY+set}" ] || set -- "$@" "HTTPS_PROXY=$HTTPS_PROXY"
		[ -z "${NO_PROXY+set}" ] || set -- "$@" "NO_PROXY=$NO_PROXY"
		[ -z "${SSL_CERT_FILE+set}" ] || set -- "$@" "SSL_CERT_FILE=$SSL_CERT_FILE"
		[ -z "${SSL_CERT_DIR+set}" ] || set -- "$@" "SSL_CERT_DIR=$SSL_CERT_DIR"
		exec env -i "$@" make SHELL=/bin/sh MAKEFLAGS= --no-print-directory check
	)
}

# protected_intact DIR: the gates run code of the change (its tests, its generators), so what they ran may have
# rewritten a protected file or added one. Every protected file must still be the base's, and no file may have been
# added under a protected directory. Prints the first path that is not.
protected_intact() {
	tab="$(printf '\t')"
	index_lines "$work/ibase" | select_paths protected | awk -F '\t' '{ split($1, a, " "); print a[2] "\t" $2 }' >"$work/expected.txt"
	cut -f2 "$work/expected.txt" >"$work/paths.txt"
	(
		cd "$1"
		while IFS="$tab" read -r sha path; do
			if [ "$(g hash-object --no-filters -- "$path" 2>/dev/null)" != "$sha" ]; then
				echo "$path"
				exit 1
			fi
		done <"$work/expected.txt"
		while IFS= read -r entry; do
			case "$entry" in
			*/)
				find "${entry%/}" \( -type f -o -type l \) | sort >"$work/actual.txt"
				awk -v e="$entry" 'index($0, e) == 1' "$work/paths.txt" | sort >"$work/wanted.txt"
				if ! cmp -s "$work/actual.txt" "$work/wanted.txt"; then
					comm -3 "$work/actual.txt" "$work/wanted.txt" | head -1 | tr -d '\t'
					exit 1
				fi
				;;
			esac
		done <"$work/protected.txt"
	)
}

# checkout INDEX DIR: the files of an index into DIR, with no attribute, filter or conversion honoured.
checkout() {
	# The scratch tree is a repository too (the secrets gate reads history): a fresh one, holding the base and the head.
	g init -q "$2"
	GIT_INDEX_FILE="$1" g --git-dir="$gitdir" --work-tree="$2" checkout-index -a -f -q
	g -C "$2" fetch -q --no-tags "$gitdir" "$head:refs/heads/change" "$base:refs/heads/main"
	g -C "$2" symbolic-ref HEAD refs/heads/change
}

verdict=none
reason=""
if [ "$bootstrap" = no ]; then
	# ---- 2. the scratch tree ------------------------------------------------------------------------------------
	index_lines "$work/ihead" | select_paths other >"$work/head-other.txt"
	# Symlinks and submodules in the change's files could point out of the tree; a second Makefile would be read
	# instead of the base's; a dot-file at the root is a configuration the gates would pick up. All refused.
	odd="$(awk '$1 == "120000" || $1 == "160000" { print "a symlink or submodule: " substr($0, index($0, "\t") + 1) }' "$work/head-other.txt")"
	[ -n "$odd" ] || odd="$(cut -f2- "$work/head-other.txt" | awk '
		{ low = tolower($0); n = split(low, parts, "/"); leaf = parts[n] }
		leaf == "makefile" || leaf == "gnumakefile" || leaf == "makefile.in" { print "another makefile: " $0 }
		$0 ~ /^\./ { print "a dot-file at the root, which no protected list names: " $0 }' | head -1)"
	if [ -n "$odd" ]; then
		verdict=fail
		reason="$odd"
		echo "judge: refused: $reason" >&2
	else
		{ cat "$work/head-other.txt"; index_lines "$work/ibase" | select_paths protected; } |
			GIT_INDEX_FILE="$work/idx" g update-index --index-info
		checkout "$work/idx" "$work/verdict"
		echo "judge: verdict: the gates of $baseref run over its protected files and the change's others"
		if make_check "$work/verdict" "$cache/tools-base"; then verdict=pass; else verdict=fail; reason="the gates of the base failed"; fi
		if touched="$(protected_intact "$work/verdict")"; then :; else
			verdict=fail
			reason="the gates changed a protected path while they ran: $touched"
		fi
	fi
fi

# ---- 4. a change to a protected path ---------------------------------------------------------------------------
own=skipped
approval=no
if [ "$bootstrap" = yes ] || [ -s "$work/changed.txt" ]; then
	approval=yes
	echo "judge: the change touches the protected set:"
	sed 's/^/  /' "$work/changed.txt"
	# (a) the change's own gates, in its own checkout.
	checkout "$work/ihead" "$work/own"
	echo "judge: the change's own gates (information, but they must pass too):"
	if make_check "$work/own" "$cache/tools-change"; then own=pass; else own=fail; fi
	# (b) what the change loosened, by comparison: information only.
	if [ "$bootstrap" = no ] && [ -d "$work/own/tools/protect" ]; then
		echo "judge: what was loosened (information only, never the verdict):"
		if (cd "$work/own" && env -i "PATH=$(dirname "$gobin"):/usr/bin:/bin" "HOME=$work/home" "TMPDIR=$work/tmp" "GOCACHE=$gocache" \
			"GOMODCACHE=$gomodcache" "GOFLAGS=-modcacherw" go run ./tools/protect "$work/verdict" "$work/own"); then
			echo "judge: the comparison found nothing loosened"
		else
			echo "judge: the comparison found the loosening listed above (information only)"
		fi
	fi
fi

# ---- (c) the summary and the exit status -------------------------------------------------------------------------
mkdir -p "$root/bin"
{
	printf '{\n  "verdict": "%s",\n  "own_check": "%s",\n  "bootstrap": "%s",\n  "approval_required": "%s",\n' "$verdict" "$own" "$bootstrap" "$approval"
	printf '  "base": "%s",\n  "head": "%s",\n  "protected_changed": [' "$base" "$head"
	printf '%s' "$(sed 's/.*/"&"/' "$work/changed.txt" | paste -sd, -)"
	printf ']\n}\n'
} >"$root/bin/judge-summary.json"

if [ "$bootstrap" = no ] && [ "$verdict" != pass ]; then
	die "FAIL: $reason"
fi
if [ "$own" = fail ]; then
	die "FAIL: the change's own gates failed"
fi
if [ "$approval" = yes ]; then
	echo "judge: OWNER APPROVAL REQUIRED: the verdict is $verdict and the protected paths above changed (bin/judge-summary.json)"
	exit 3
fi
echo "judge: pass: no protected path changed and the gates of the base pass"
