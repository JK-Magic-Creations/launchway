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
#     variables, SHELL and MAKEFLAGS fixed on the command line, nothing sourced from the change), in a sandbox
#     when bubblewrap is available (read-only view of everything but the run's own directories, a private /tmp, no
#     home directory, every process killed when the run ends) and otherwise in its own session whose process group is
#     killed afterwards. The gate tools are built first, by the base's Makefile, from the base's pins, before any
#     code of the change runs, into a directory the run cannot write (or whose hashes are checked afterwards).
#     The verdict is the exit status of that run AND the judge's own re-check afterwards, computed from state the
#     judge keeps in its own variables and in a directory the run cannot reach: every protected file (content and
#     mode) is still the base's, nothing was added under a protected directory, no tool changed, the module cache
#     still verifies.
#  4. When the change touches a protected path (or this is the bootstrap, the merge that introduces the judge):
#     runs the change's own `make check` too, prints the semantic comparison of the gate files as information
#     only, lists the protected paths, writes bin/judge-summary.json and exits with status 3.
#
# Exit status: 0 the verdict is pass and no protected path changed; 1 the verdict is fail or something could
# not be trusted; 3 the verdict is pass and the owner's approval is required (protected paths changed); 4 the base's
# gates failed, but a protected path changed and the change's own gates pass: only an explicit approve-despite by the owner.
# The pipeline file and this script must be taken from the target branch by the build platform, and a change to a
# protected path must need the owner's approval there: see docs/gates.md.
set -eu

unset SSH_ASKPASS GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES \
	GIT_COMMON_DIR GIT_NAMESPACE GIT_CEILING_DIRECTORIES GIT_CONFIG GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never
export GIT_ALLOW_PROTOCOL=file GIT_PROTOCOL_FROM_USER=0
export GIT_NO_REPLACE_OBJECTS=1 GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_ATTR_NOSYSTEM=1
# The Go environment of the judge itself, before ANY go command: never another toolchain (the module cache a toolchain would be
# fetched into is one a run can write), no go.env file, no flags or private-module settings from the caller. Every go command before
# the toolchain copy is made runs from the judge's state directory, never inside the change's tree.
export GOTOOLCHAIN=local GOENV=off GOFLAGS='' GONOSUMCHECK='' GONOSUMDB='' GOPRIVATE='' GOINSECURE='' GOWORK=off GOVCS='*:off'
unset GOROOT

# safe TEXT: one line, control characters visible. Everything that comes from the change and is printed passes through
# safe (one line) or san (many lines), so no line of the change can look like a line of the judge.
safe() { printf '%s' "$*" | cat -v | tr '\n' ' '; }
# san: every line made visible (cat -v) and prefixed with "| ", which no line of the judge starts with.
san() { cat -v | sed 's/^/| /'; }

die() {
	echo "judge: $(safe "$*")" >&2
	exit 1
}

# THE GIT RULE. Once judged code has run, nothing it could write is executed, used as a working directory, configuration, cache or
# environment by a program that runs outside the sandbox, or parsed by anything but plain file reads here. So every git command of
# the judge goes through one of two functions, and no other line of this file says `git`:
#  - g: the judge's own repository (jgit, a bare repository the judge made in its state directory, with the history of the base and
#    the head fetched into it before any run) with a neutral configuration; it never reads the repository the checkout came from
#    and never a repository inside a run directory;
#  - gn: the same neutral configuration with no repository chosen, for a repository the judge creates itself in a directory that
#    no run has touched (a fresh checkout), and for creating jgit.
# Both ignore attributes, filters, conversions, hooks and the file system monitor.
jgit=""
g() {
	if [ -n "$jgit" ]; then set -- --git-dir="$jgit" "$@"; fi
	git -c core.attributesFile=/dev/null -c core.autocrlf=false -c core.eol=lf -c core.safecrlf=false \
		-c core.fsmonitor=false -c core.hooksPath=/dev/null "$@"
}
gn() {
	git -c core.attributesFile=/dev/null -c core.autocrlf=false -c core.eol=lf -c core.safecrlf=false \
		-c core.fsmonitor=false -c core.hooksPath=/dev/null "$@"
}

# judge.sh --protected-changed BASE_REF only says whether a protected path differs between the working tree (HEAD and
# whatever is uncommitted) and the merge base with the base: it prints "changed" or "unchanged", and any other
# outcome, a failure included, must be read as "changed". It reads the protected list exactly as the judge does.
probe=no
if [ "${1-}" = --protected-changed ]; then
	probe=yes
	shift
fi
[ $# -eq 1 ] || die "usage: judge.sh [--protected-changed] refs/remotes/<remote>/main | refs/heads/main"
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
base="$(g rev-parse --verify --quiet "$baseref^{commit}")" || die "$baseref does not resolve: fetch the target branch first"
head="$(g rev-parse --verify --quiet 'HEAD^{commit}')" || die "HEAD does not resolve"
if [ "$probe" = yes ]; then
	base="$(g merge-base "$base" "$head")" || die "no merge base with $baseref"
else
	[ -z "$(g status --porcelain --untracked-files=no)" ] || die "uncommitted changes: the judge judges the committed HEAD, so commit first"
	g merge-base --is-ancestor "$base" "$head" || die "the tip of $baseref is not an ancestor of HEAD: rebase on it first"
fi

bootstrap=no
if [ "$probe" = no ] && ! g cat-file -e "$base:scripts/ci/judge.sh" 2>/dev/null; then
	bootstrap=yes
	echo "judge: BOOTSTRAP: $baseref has no judge, so this change introduces it and only the owner can approve it"
fi

# ---- where things live -----------------------------------------------------------------------------------------
# state: the judge's own directory. The run sees it read-only (sandbox) or never learns where it is (the judge keeps
#        what it trusts in shell variables, and recomputes it from Git after the run).
# run:   the only place the run may write, apart from the build caches. It is not inside, above or beside state.
cache="${HOME:?the judge keeps its cache under HOME}/.cache/launchway-judge"
mkdir -p "$cache"
state="$(mktemp -d "$cache/state.XXXXXX")"
# run, rungocache, rungomod: the directories of the run now going (see fresh_run). Each run has new ones; nothing flows from a
# run into another one except through Git objects.
run=""
rungocache=""
rungomod=""
warmcache=""
cleanup() {
	if type pg_down >/dev/null 2>&1; then pg_down; fi
	for cl_dir in "$state" "$run" "$rungocache" "$rungomod"; do
		[ -z "$cl_dir" ] || { if chmod -R u+w "$cl_dir" 2>/dev/null; then :; fi; rm -rf "$cl_dir"; }
	done
}
trap cleanup EXIT HUP INT TERM
mkdir -p "$state/home" "$state/tmp"
: >"$state/survivors"
# judgetoken marks every process a run starts (each run adds a suffix of its own); the judge looks for it after each run.
# viewtoken delimits the owner view and is never given to a run.
judgetoken="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
viewtoken="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
if [ "$probe" = no ]; then echo "judge: output token $viewtoken (the owner view below is delimited by it; lines that start with '| ' come from the change)"; fi

tab="$(printf '\t')"

# jgit: the judge's own repository, made now, before any run, from the repository the checkout came from. From here on every git
# command is run on it (see g). The attributes file resets every attribute: the change's .gitattributes is data, never honoured.
if [ "$probe" = no ]; then
	gn init -q --bare "$state/judge.git"
	mkdir -p "$state/judge.git/info"
	printf '* diff -filter -ident -text -eol -working-tree-encoding\n' >"$state/judge.git/info/attributes"
	gn --git-dir="$state/judge.git" fetch -q --no-tags "$gitdir" "$head:refs/heads/change" "$base:refs/heads/main" || die "the history could not be copied into the judge's own repository"
	jgit="$state/judge.git"
fi

# ---- the protected set: the base's list (the change's own only in the bootstrap) ------------------------------
rulesrev="$base"
[ "$bootstrap" = no ] || rulesrev="$head"
# The list is read by layout: one path per line between `  "protected": [` and `  ]`. Any line in that block that does
# not have that layout, or a block that does not end, fails the judge: a shorter list would protect less.
protblock="$(g show "$rulesrev:quality/rules.json" | sed -n '/^  "protected": \[$/,/^  \]/p')"
[ -n "$protblock" ] || die "quality/rules.json of the base lists no protected paths"
printf '%s\n' "$protblock" | tail -n 1 | grep -qx '  \],\{0,1\}' || die "quality/rules.json: the protected list is missing or does not end with a line of two spaces and a bracket"
prot="$(printf '%s\n' "$protblock" | sed '1d;$d' | sed -n 's/^    "\([^",\\]*\)",\{0,1\}$/\1/p')"
[ -n "$prot" ] || die "quality/rules.json of the base lists no protected paths"
[ "$(printf '%s\n' "$protblock" | sed '1d;$d' | wc -l)" -eq "$(printf '%s\n' "$prot" | wc -l)" ] || die "quality/rules.json: a line of the protected list is not of the form '    \"path\",', and a list read in part would protect less"

# select_paths protected|other: filters tree lines (anything, then TAB, then the path) by the protected list. An entry
# that ends in / is a directory; any other entry is one file.
select_paths() {
	awk -v want="$1" -v list="$prot" '
		BEGIN { n = split(list, entries, "\n") }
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
# lstree REV: every file of a revision, "mode type sha TAB path".
lstree() { g ls-tree -r -z --full-tree "$1" | tr '\0' '\n'; }
# entries REV: the protected files of a revision, "path TAB mode sha", sorted.
entries() { lstree "$1" | select_paths protected | awk -F '\t' '{ split($1, a, " "); print $2 "\t" a[1] " " a[3] }' | LC_ALL=C sort; }

for rev in "$head" "$base"; do
	[ "$(g ls-tree -r -z --full-tree "$rev" | tr -cd '\n' | wc -c)" -eq 0 ] || die "a path contains a newline"
done

if [ "$probe" = yes ]; then
	# The working tree as a tree object: HEAD plus every change on disk, untracked files included.
	GIT_INDEX_FILE="$state/iprobe" g read-tree "$head"
	GIT_INDEX_FILE="$state/iprobe" g add -A
	worktree="$(GIT_INDEX_FILE="$state/iprobe" g write-tree)"
	entries "$base" >"$state/base-protected.txt"
	entries "$worktree" >"$state/head-protected.txt"
	if cmp -s "$state/base-protected.txt" "$state/head-protected.txt"; then echo unchanged; else echo changed; fi
	exit 0
fi

# ---- changed protected paths (informational, and the reason for the approval) -------------------------------------
# Content, mode, additions, removals and renames into or out of the set all show as a difference of the two lists.
entries "$base" >"$state/base-protected.txt"
entries "$head" >"$state/head-protected.txt"
changed="$({
	LC_ALL=C comm -23 "$state/base-protected.txt" "$state/head-protected.txt"
	LC_ALL=C comm -13 "$state/base-protected.txt" "$state/head-protected.txt"
} | cut -f1 | LC_ALL=C sort -u)"
note_change() { changed="$(printf '%s\n%s\n' "$changed" "$1" | sed '/^$/d' | LC_ALL=C sort -u)"; }
modlines() { g show "$1:go.mod" | awk '/^(go|toolchain|tool)([ \t(]|$)/'; }
if [ "$bootstrap" = no ]; then
	[ "$(modlines "$base")" = "$(modlines "$head")" ] || note_change "go.mod (go, toolchain or tool lines)"
	# The gate tools are built from the base's module graph; any line of the base's go.mod or go.sum that the change
	# edits or removes could swap a dependency under them. Adding lines is fine.
	for modfile in go.mod go.sum; do
		g show "$base:$modfile" 2>/dev/null | LC_ALL=C sort -u >"$state/mod-base"
		g show "$head:$modfile" 2>/dev/null | LC_ALL=C sort -u >"$state/mod-head"
		[ -z "$(LC_ALL=C comm -23 "$state/mod-base" "$state/mod-head")" ] || note_change "$modfile (a line of the base was edited or removed)"
	done
fi

# ---- what the owner is shown, computed now, from the two trees, before any code of the change runs ----------------
# It is derived from Git objects only: a bare scratch repository whose own attributes file resets every attribute (the
# change's .gitattributes is data, never honoured), a text diff with no conversion or external program, and the result
# held in shell variables, so nothing a run writes can change it. Printed at the end, and also written to a file.
ownerview=""
ownerlines=0
rulesview=""
owner_view() {
	set --
	while IFS= read -r ov_entry; do
		[ -z "$ov_entry" ] || set -- "$@" ":(literal)$ov_entry"
	done <<EOF_PROT
$prot
EOF_PROT
	case "$changed" in *"go.mod ("*) set -- "$@" ":(literal)go.mod" ;; esac
	case "$changed" in *"go.sum ("*) set -- "$@" ":(literal)go.sum" ;; esac
	g -c diff.noprefix=false -c diff.mnemonicPrefix=false -c core.quotePath=false \
		diff -M --raw --patch --text --no-textconv --no-ext-diff --full-index --no-color --ignore-submodules=none \
		"$base" "$head" -- "$@" >"$state/view.diff" || die "the diff of the protected paths could not be computed"
	# A shell variable cannot hold a NUL byte, so each one is shown as a tilde rather than dropped.
	ownerview="$(tr '\000' '~' <"$state/view.diff")"
	ownerlines="$(printf '%s\n' "$ownerview" | wc -l | tr -d ' ')"
	# quality/rules.json: every line the change removed and every line it added (one rule or home per line).
	for ov_rev in base head; do
		ov_ref="$base"
		[ "$ov_rev" = base ] || ov_ref="$head"
		if g cat-file -e "$ov_ref:quality/rules.json" 2>/dev/null; then
			g show "$ov_ref:quality/rules.json" | LC_ALL=C sort >"$state/rules-$ov_rev"
		else
			: >"$state/rules-$ov_rev"
		fi
	done
	rulesview="$({
		LC_ALL=C comm -23 "$state/rules-base" "$state/rules-head" | sed 's/^/  removed: /'
		LC_ALL=C comm -13 "$state/rules-base" "$state/rules-head" | sed 's/^/  added:   /'
	})"
}
if [ "$probe" = no ] && [ -n "$changed" ]; then owner_view; fi

# ---- the Go toolchain of every run: the pinned official release, in a private copy no run can write ----------------
# The release is the one the rules revision (main, never the change) names in go.mod, and tools/toolchain.pins of that revision
# pins what it must be: the hash over the content of every one of its files. The judge copies a toolchain into its own state
# directory (the host's if the copy has the pinned hash, as the pipeline's image does; otherwise the official archive, which must have
# the pinned archive hash), hashes the COPY, and refuses anything else. No go command runs before that: the host's go is never
# started. The copy is mounted read-only in the sandbox, every run has GOTOOLCHAIN=local, and the hash is checked again after each run.
tc_print() {
	(cd "$1" && { find . -type f -print0 | LC_ALL=C sort -z | xargs -0 -P4 -n200 sha256sum; find . -type l -printf '%p -> %l\n' | LC_ALL=C sort; } | LC_ALL=C sort | sha256sum | cut -d' ' -f1)
}
tcwant="$(g show "$rulesrev:go.mod" 2>/dev/null | awk '$1 == "go" { print $2; exit }')"
[ -n "$tcwant" ] || die "go.mod of $rulesrev names no go release"
case "$(uname -s)/$(uname -m)" in
Linux/x86_64) tcplatform=linux/amd64 ;;
Linux/aarch64 | Linux/arm64) tcplatform=linux/arm64 ;;
Darwin/arm64) tcplatform=darwin/arm64 ;;
Darwin/x86_64) tcplatform=darwin/amd64 ;;
*) die "no pinned Go toolchain for this platform: $(uname -s)/$(uname -m)" ;;
esac
tcpin="$(g show "$rulesrev:tools/toolchain.pins" 2>/dev/null | awk -v v="go$tcwant" -v p="$tcplatform" '$1 == v && $2 == p { print $3 " " $4; exit }')"
[ -n "$tcpin" ] || die "tools/toolchain.pins of $rulesrev has no line for go$tcwant on $tcplatform"
tcarchivesha="${tcpin% *}"
tcprint="${tcpin#* }"
goroot="$state/goroot"
tchost=""
if tcbin="$(command -v go 2>/dev/null)" && tcbin="$(readlink -f "$tcbin")"; then tchost="$(dirname "$(dirname "$tcbin")")"; fi
tcok=no
if [ -n "$tchost" ] && [ -f "$tchost/VERSION" ]; then
	if cp -a "$tchost" "$goroot" 2>/dev/null && [ "$(tc_print "$goroot")" = "$tcprint" ]; then tcok=yes; fi
fi
if [ "$tcok" = no ]; then
	if [ -d "$goroot" ]; then
		chmod -R u+w "$goroot"
		rm -rf "$goroot"
	fi
	tcarchive="go$tcwant.$(printf '%s' "$tcplatform" | tr / -).tar.gz"
	mkdir -p "$cache/toolchain-dl"
	if [ ! -f "$cache/toolchain-dl/$tcarchive" ]; then
		command -v curl >/dev/null 2>&1 || die "the host's Go is not the pinned go$tcwant, and curl is not here to fetch the archive"
		echo "judge: the host's Go is not the pinned go$tcwant release: fetching the official archive (checked against tools/toolchain.pins)"
		curl -fsSL -o "$state/tc.download" "https://go.dev/dl/$tcarchive" || die "the Go archive $tcarchive could not be fetched"
		mv "$state/tc.download" "$cache/toolchain-dl/$tcarchive"
	fi
	cp "$cache/toolchain-dl/$tcarchive" "$state/tc.tgz"
	[ "$(sha256sum "$state/tc.tgz" | cut -d' ' -f1)" = "$tcarchivesha" ] || die "the Go archive $tcarchive does not have the hash pinned in tools/toolchain.pins of $rulesrev"
	mkdir "$state/tcx"
	tar -xzf "$state/tc.tgz" -C "$state/tcx" || die "the Go archive could not be unpacked"
	mv "$state/tcx/go" "$goroot"
	[ "$(tc_print "$goroot")" = "$tcprint" ] || die "the unpacked Go release does not have the pinned tree hash"
fi
chmod -R a-w "$goroot"
gopath="$goroot/bin"
export PATH="$gopath:$PATH"
tchave="$(cd "$state" && env -i PATH=/usr/bin:/bin GOROOT="$goroot" GOTOOLCHAIN=local GOFLAGS= HOME="$state/home" "$goroot/bin/go" env GOVERSION)" || die "the Go toolchain copy does not run"
[ "$tchave" = "go$tcwant" ] || die "the Go toolchain is $tchave, but $rulesrev names go$tcwant: the judge runs main's release or nothing"
# tc_check: after a run, the copy is what it was.
tc_check() {
	[ "$(tc_print "$goroot")" = "$tcprint" ] || die "a run changed the Go toolchain the judge runs with (a binary or a file of $goroot): no verdict can be trusted"
}

# ---- environment of every run ---------------------------------------------------------------------------------
# The user's own module cache is only ever read: it seeds a private one (a proxy of files), and no run can see it writable.
usermodcache="$(cd "$state" && go env GOMODCACHE)"
case "${GOPROXY:-}" in
"") GOPROXY="$(cd "$state" && go env GOPROXY)" ;;
esac
if [ -d "$usermodcache/cache/download" ]; then GOPROXY="file://$usermodcache/cache/download,$GOPROXY"; fi
export GOPROXY
# pg_service_url: where the pipeline's test database is, for a step with no container engine. The step's own environment first;
# otherwise the default that scripts/ci/go-env.sh of the rules revision writes, read from Git as data (one line is matched; nothing is
# sourced, and nothing of the change's checkout is read).
pg_service_url="${LAUNCHWAY_TEST_POSTGRES:-}"
if [ -z "$pg_service_url" ]; then
	pg_service_url="$(g show "$rulesrev:scripts/ci/go-env.sh" 2>/dev/null | grep -m 1 "^export LAUNCHWAY_TEST_POSTGRES=" | cut -d '-' -f 2- | tr -d '"}')"
fi
# gomodcache: the judge's private copy, filled by its trusted steps; a run gets a copy of it of its own (rungomod).
gomodcache="$state/modcache"
mkdir -p "$gomodcache"

# The probe is the real invocation (a new /proc and /dev included): a container that can create user namespaces but not mount a
# procfs has no sandbox, and the judge says so instead of failing every gate.
sandbox=none
if [ "${JUDGE_SANDBOX:-auto}" != none ] && command -v bwrap >/dev/null 2>&1 && bwrap --ro-bind / / --unshare-pid --proc /proc --dev /dev true 2>/dev/null; then
	sandbox=bwrap
fi
echo "judge: the run is isolated with: $sandbox"

# isolate COMMAND...: the command runs where it can write only the run's own directories, its own build cache and the module cache, with a
# private /tmp, no home directory, and nothing left running afterwards: a sandbox when there is one, otherwise a new
# session whose whole process group is killed when the command ends.
isolate() {
	if [ "$sandbox" = bwrap ]; then
		status=0
		bwrap --die-with-parent --new-session --unshare-pid --unshare-ipc --unshare-uts \
			--ro-bind / / --dev /dev --proc /proc --tmpfs /tmp --tmpfs "${HOME:-/tmp}" \
			--ro-bind "$goroot" "$goroot" --ro-bind "$gopath" "$gopath" --ro-bind "$cache" "$cache" \
			--bind "$run" "$run" --bind "$rungocache" "$rungocache" --bind "$rungomod" "$rungomod" \
			"$@" </dev/null || status=$?
		reap
		tc_check
		return "$status"
	fi
	status=0
	setsid "$@" </dev/null &
	pid=$!
	wait "$pid" || status=$?
	# Anything the command left running in its group is killed here; a process that started a session of its own is
	# found by reap, through the token in its environment.
	if kill -KILL "-$pid" 2>/dev/null; then :; fi
	# A process started in the last instant of the run may not have its token on show yet: look after a short pause.
	sleep 0.3
	# A killed process is gone a moment later (where nothing reaps orphans, as in a container, its zombie stays but holds no
	# environment): give the group that moment, so only a process that is still running is a survivor.
	settle_try=0
	while [ "$settle_try" -lt 10 ] && [ -n "$(holders)" ]; do
		sleep 0.1
		settle_try=$((settle_try + 1))
	done
	reap
	tc_check
	return "$status"
}

# holders: the processes that carry a token of this judge. One grep reads every environment, a variable at a time (-z): a
# loop that started programs for each process of the machine took seconds, at every gate.
holders() {
	{ grep -lsz "^JUDGE_RUN_TOKEN=$judgetoken\\." /proc/[0-9]*/environ || :; } | while IFS= read -r hd_env; do
		hd_env="${hd_env#/proc/}"
		echo "${hd_env%/environ}"
	done
}

# reap: finds every process that carries a token of this judge (whatever session or group it is in), kills it, and notes
# it in $state/survivors. A process that was started with an environment of its own (exec env -i) is not found, which is
# why an outcome that asks for approval is refused when there is no sandbox.
reap() {
	rp_try=0
	while [ "$rp_try" -lt 5 ]; do
		rp_found=""
		for rp_pid in $(holders); do
			rp_found="$rp_found $rp_pid"
		done
		[ -n "$rp_found" ] || return 0
		# A write that fails (a full disk) must never read as "no survivors": the run it belongs to fails instead.
		if ! printf '%s\n' "$rp_found" >>"$state/survivors"; then
			echo "judge: the survivors of a run could not be recorded" >&2
			for rp_pid in $rp_found; do
				if kill -KILL "$rp_pid" 2>/dev/null; then :; fi
			done
			exit 1
		fi
		for rp_pid in $rp_found; do
			if kill -KILL "$rp_pid" 2>/dev/null; then :; fi
		done
		rp_try=$((rp_try + 1))
		sleep 0.2
	done
}

# clean_run ISOLATED GOCACHE GOMODCACHE HOME TMP COMMAND...: only the variables named here exist for the command.
clean_run() {
	cr_isolated="$1" cr_gocache="$2" cr_gomod="$3" cr_home="$4" cr_tmp="$5"
	shift 5
	[ -z "${GOPROXY+set}" ] || set -- "GOPROXY=$GOPROXY" "$@"
	[ -z "${GOSUMDB+set}" ] || set -- "GOSUMDB=$GOSUMDB" "$@"
	[ -z "${HTTP_PROXY+set}" ] || set -- "HTTP_PROXY=$HTTP_PROXY" "$@"
	[ -z "${HTTPS_PROXY+set}" ] || set -- "HTTPS_PROXY=$HTTPS_PROXY" "$@"
	[ -z "${NO_PROXY+set}" ] || set -- "NO_PROXY=$NO_PROXY" "$@"
	[ -z "${SSL_CERT_FILE+set}" ] || set -- "SSL_CERT_FILE=$SSL_CERT_FILE" "$@"
	[ -z "${SSL_CERT_DIR+set}" ] || set -- "SSL_CERT_DIR=$SSL_CERT_DIR" "$@"
	# The address of this run's own throwaway PostgreSQL (see pg_up), given to a run that is isolated and to nothing else.
	if [ "$cr_isolated" = yes ] && [ -n "${pg_url:-}" ]; then set -- "LAUNCHWAY_TEST_POSTGRES=$pg_url" "$@"; fi
	# The commit under test, for a gate that must read the files of the change from Git: the checkout of a run has no index of its own.
	if [ "$cr_isolated" = yes ] && [ -n "${head:-}" ]; then set -- "JUDGE_COMMIT=$head" "$@"; fi
	if [ "$cr_isolated" = yes ]; then set -- "JUDGE_RUN_TOKEN=$judgetoken.$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')" "$@"; fi
	# Go never starts a version control tool (GOVCS), and a git it started could speak only https (outside the sandbox) or https and
	# local files (inside it): never ext::, which runs a program.
	cr_protocols=https
	if [ "$cr_isolated" = yes ]; then cr_protocols=file:https; fi
	set -- /usr/bin/env -i "PATH=$gopath:/usr/local/bin:/usr/bin:/bin" "HOME=$cr_home" "TMPDIR=$cr_tmp" "GOTMPDIR=$cr_tmp" \
		"GOCACHE=$cr_gocache" "GOMODCACHE=$cr_gomod" "GOROOT=$goroot" "GOTOOLCHAIN=local" "GOENV=off" "GOWORK=off" "GOVCS=*:off" "GIT_ALLOW_PROTOCOL=$cr_protocols" "LC_ALL=C.UTF-8" \
		"GIT_CONFIG_NOSYSTEM=1" "GIT_CONFIG_GLOBAL=/dev/null" "LAUNCHWAY_JUDGE=1" "$@"
	if [ "$cr_isolated" = yes ]; then isolate "$@"; else "$@"; fi
}

# checkout INDEX DIR [git]: the files of an index into DIR, with no attribute, filter or conversion honoured. By
# default DIR is a repository too (the secrets gate reads history): a fresh one, holding the base and the head.
checkout() {
	[ ! -e "$2" ] || die "the directory for a checkout exists already: $2"
	mkdir -p "$2"
	if [ "${3:-git}" = git ]; then
		gn init -q "$2"
	fi
	GIT_INDEX_FILE="$1" g --work-tree="$2" checkout-index -a -f -q
	if [ "${3:-git}" = git ]; then
		gn -C "$2" fetch -q --no-tags "$jgit" "$head:refs/heads/change" "$base:refs/heads/main"
		gn -C "$2" symbolic-ref HEAD refs/heads/change
	fi
}
# index_of REV INDEXFILE
index_of() { GIT_INDEX_FILE="$2" g read-tree "$1"; }

# ---- the gate tools: built by the base's Makefile before any code of the change runs ---------------------------------
# A tool is whatever `make tools` puts in bin/tools. They are built from the Makefile of the base (the change's only
# in the bootstrap), in a tree that holds nothing of the change, with caches of their own that no run writes.
toolstore="$state/tools-empty"
mkdir -p "$toolstore"
trusted_done=no
gatelist=""
toolsmanifest=""
# trusted_step: everything that must exist before any code of the change runs, built from the base (the change's own
# only in the bootstrap) in a tree that holds nothing of the change, with caches that no run writes:
#  - the tools (`make tools`): the pinned ones and this repository's own gate tools, as binaries in a store the run
#    sees read-only, so no gate tool is compiled from a cache a run could have written;
#  - the warm build cache (`make warm`): everything the gates compile, from which the run's own cache is copied.
trusted_step() {
	[ "$trusted_done" = no ] || return 0
	trusted_done=yes
	bt_tree="$state/toolstree"
	index_of "$rulesrev" "$state/itools"
	checkout "$state/itools" "$bt_tree" plain
	if [ "$sandbox" = bwrap ]; then
		bt_gocache="$cache/tools-gocache"
		bt_gomod="$cache/tools-gomod"
	else
		# No sandbox: nothing persistent is safe from the run, so everything is built afresh and discarded.
		bt_gocache="$state/tools-gocache"
		bt_gomod="$state/tools-gomod"
	fi
	mkdir -p "$bt_gocache" "$bt_gomod" "$bt_tree/bin"
	if (cd "$bt_tree" && make --no-print-directory -n tools >/dev/null 2>&1); then
		bt_key="$tcwant-$(g rev-parse "$rulesrev:Makefile")-$(g rev-parse --quiet --verify "$rulesrev:scripts" || echo none)-$(g rev-parse --quiet --verify "$rulesrev:tools" || echo none)-$(g rev-parse "$rulesrev:go.mod")"
		if [ "$sandbox" = bwrap ]; then toolstore="$cache/tools/$bt_key"; else toolstore="$state/tools"; fi
		if [ ! -e "$toolstore/.complete" ]; then
			echo "judge: building the gate tools (a trusted step, before any code of the change runs)"
			# Built beside the store and moved into place whole, so two judges on one machine never share a half-built store.
			mkdir -p "$(dirname "$toolstore")"
			bt_built="$(mktemp -d "$toolstore.build.XXXXXX")"
			ln -sfn "$bt_built" "$bt_tree/bin/tools"
			(cd "$bt_tree" && clean_run no "$bt_gocache" "$bt_gomod" "$state/home" "$state/tmp" \
				make SHELL=/bin/sh MAKEFLAGS= --no-print-directory tools) || die "the gate tools could not be built"
			: >"$bt_built/.complete"
			if [ ! -e "$toolstore/.complete" ]; then
				rm -rf "$toolstore"
				mv -T "$bt_built" "$toolstore" 2>/dev/null || [ -e "$toolstore/.complete" ] || die "the gate tools could not be put in place"
			fi
			rm -rf "$bt_built"
		fi
		ln -sfn "$toolstore" "$bt_tree/bin/tools"
	fi
	# The comparison tool comes from the base's own source when the base's Makefile did not build it: the comparison is
	# only information, but it has to be able to run.
	if [ ! -x "$toolstore/bin/protect" ] && [ -d "$bt_tree/tools/protect" ] && [ -f "$bt_tree/go.mod" ]; then
		mkdir -p "$toolstore/bin"
		(cd "$bt_tree" && clean_run no "$bt_gocache" "$bt_gomod" "$state/home" "$state/tmp" \
			go build -o "$toolstore/bin/protect" ./tools/protect) || die "the comparison tool could not be built from the base"
	fi
	# The gates the base lists, taken before any run; empty when its Makefile has no `gates` target.
	gatelist=""
	if bt_gates="$(cd "$bt_tree" && clean_run no "$bt_gocache" "$bt_gomod" "$state/home" "$state/tmp" make SHELL=/bin/sh MAKEFLAGS= --no-print-directory -s gates 2>/dev/null)"; then
		case "$bt_gates" in *[!A-Za-z0-9_\ -]*) die "the base's gate list holds something that is not a gate name" ;; esac
		gatelist="$bt_gates"
	fi
	if (cd "$bt_tree" && make --no-print-directory -n warm >/dev/null 2>&1); then
		bt_warm_key="$(g rev-parse "$rulesrev:go.mod")-$(g rev-parse --quiet --verify "$rulesrev:go.sum" || echo none)"
		if [ "$sandbox" = bwrap ]; then warmcache="$cache/gocache-warm/$bt_warm_key"; else warmcache="$state/gocache-warm"; fi
		mkdir -p "$warmcache"
		echo "judge: warming the build cache (a trusted step)"
		(cd "$bt_tree" && clean_run no "$warmcache" "$bt_gomod" "$state/home" "$state/tmp" \
			make SHELL=/bin/sh MAKEFLAGS= --no-print-directory warm) || die "the build cache could not be warmed from the base"
	fi
}

# manifest DIR: the hash of every file and link of a directory.
manifest() { (cd "$1" && find . \( -type f -o -type l \) -print0 | LC_ALL=C sort -z | xargs -0r sha256sum 2>&1); }

# modules_ok DIR CACHE: the module cache CACHE holds exactly what the tree's go.sum says. Only before the first run, on the judge's
# private cache and a tree just made from Git objects: nothing a run could have written is ever the input of a go command run
# outside the sandbox.
modules_ok() {
	(cd "$1" && clean_run no "$state/gocache" "$2" "$state/home" "$state/tmp" go mod download && \
		clean_run no "$state/gocache" "$2" "$state/home" "$state/tmp" go mod verify) >"$state/modules.log" 2>&1
}

# modules_verify DIR: the module cache of the run still holds what go.sum says. It runs where the run runs (the sandbox), on the
# run's own tree and cache: nothing about it is read or run outside.
modules_verify() {
	(cd "$1" && clean_run yes "$rungocache" "$rungomod" "$run/home" "$run/tmp" go mod verify)
}

# prepare DIR TOOLS: bin/tools of DIR is the tool store.
prepare() {
	(cd "$1" && mkdir -p bin && ln -s "$2" bin/tools)
}

# fresh_run: the directories of the next run: new, empty but for the warm build cache, never used by another run. The ones of
# the run before are removed (the judge has read what it needs from them by now).
fresh_run() {
	for fr_old in "$run" "$rungocache" "$rungomod"; do
		[ -z "$fr_old" ] || { if chmod -R u+w "$fr_old" 2>/dev/null; then :; fi; rm -rf "$fr_old"; }
	done
	run="$(mktemp -d)"
	rungocache="$(mktemp -d "$cache/gocache-run.XXXXXX")"
	rungomod="$(mktemp -d "$cache/gomod-run.XXXXXX")"
	mkdir -p "$run/tmp" "$run/home"
	if [ -n "$warmcache" ]; then
		cp -a --reflink=auto "$warmcache/." "$rungocache/" || die "the build cache of the run could not be made"
	fi
}
# seed_modcache: the run's module cache is a copy of the judge's private one, made just before the run.
seed_modcache() {
	cp -a --reflink=auto "$gomodcache/." "$rungomod/" || die "the module cache of the run could not be made"
}

# ---- the throwaway PostgreSQL of a run ------------------------------------------------------------------------------
# The tests need a PostgreSQL whose login is a superuser, and a superuser can start programs (COPY ... TO PROGRAM). So the
# server is never the developer's shared test server and never one the run could outlive: the judge starts its own, in
# a container of its own, with a random password and a random port on the loopback, no capability but the few the image's
# start-up needs, and nothing mounted from the host. Programs a test starts through it run inside that container, which
# cannot reach the host's files. The verdict run gets one, and the change's own run (strictly the last thing that runs
# code of the change, and nothing is read from it afterwards) gets another, so nothing one run does to the server is seen
# by the other. The container is removed when its run ends, and on a failure or a signal (cleanup).
# Where there is no container engine (the pipeline, whose step names the test-postgres service) the service is used for
# both runs: it is a container of the step's own pod that is destroyed with the pod, and the own run is still the last.
JUDGE_POSTGRES_IMAGE="${JUDGE_POSTGRES_IMAGE:-docker.io/library/postgres:17.12-alpine3.23@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5}"
pg_url=""
pg_name=""
pg_engine=""
# pg_up DIR: a server for the run of the gates of DIR, when DIR is a tree that has tests that need one (it holds the script that
# starts one on a laptop); a tree without it runs with no server, as it always did.
pg_up() {
	pg_down
	[ -f "$1/scripts/ci/test-postgres.sh" ] || return 0
	# JUDGE_ENGINE=none: no container engine is used, whatever the host has (the pipeline step's case, and the case of a judge run inside
	# a judge's sandbox, which cannot start one).
	if [ "${JUDGE_ENGINE:-}" = none ]; then pg_engine=""; elif command -v podman >/dev/null 2>&1; then pg_engine=podman; elif command -v docker >/dev/null 2>&1; then pg_engine=docker; else pg_engine=""; fi
	if [ -z "$pg_engine" ]; then
		# the pipeline's service for this step (pg_service_url, worked out before any run)
		pg_url="$pg_service_url"
		return 0
	fi
	pg_name="judge-postgres-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
	pg_password="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
	umask 077
	printf 'POSTGRES_USER=launchway\nPOSTGRES_DB=postgres\nPOSTGRES_PASSWORD=%s\nPOSTGRES_INITDB_ARGS=--auth-host=scram-sha-256\n' "$pg_password" >"$state/pg.env"
	umask 022
	if ! "$pg_engine" run -d --rm --name "$pg_name" --env-file "$state/pg.env" -p 127.0.0.1::5432 \
		--tmpfs /var/lib/postgresql/data:rw,size=4g --cap-drop=ALL --cap-add=CHOWN --cap-add=SETUID --cap-add=SETGID \
		--cap-add=FOWNER --cap-add=DAC_OVERRIDE --security-opt no-new-privileges --memory 3g --pids-limit 1024 \
		"$JUDGE_POSTGRES_IMAGE" -c max_connections=500 -c fsync=off -c synchronous_commit=off -c full_page_writes=off \
		-c shared_buffers=256MB >/dev/null 2>"$state/pg.err"; then
		rm -f "$state/pg.env"
		cat "$state/pg.err" >&2
		pg_name=""
		die "the run's PostgreSQL could not be started"
	fi
	rm -f "$state/pg.env"
	pg_i=0
	until "$pg_engine" exec -e PGPASSWORD="$pg_password" "$pg_name" psql -h 127.0.0.1 -U launchway -d postgres -tAc 'select 1' 2>/dev/null | grep -qx 1; do
		pg_i=$((pg_i + 1))
		[ "$pg_i" -le 120 ] || die "the run's PostgreSQL did not come up"
		sleep 1
	done
	pg_port="$("$pg_engine" port "$pg_name" 5432/tcp | head -n 1 | sed 's/.*://')"
	pg_url="postgres://launchway:$pg_password@127.0.0.1:$pg_port/postgres?sslmode=disable"
}
pg_down() {
	if [ -n "$pg_name" ]; then
		if "$pg_engine" rm -f "$pg_name" >/dev/null 2>&1; then :; fi
		pg_name=""
	fi
	pg_url=""
}

# make_check DIR: the gates of DIR as one `make check`, isolated (the tool store is linked in by prepare).
make_check() {
	(cd "$1" && clean_run yes "$rungocache" "$rungomod" "$run/home" "$run/tmp" make SHELL=/bin/sh MAKEFLAGS= --no-print-directory check)
}

# make_gate DIR GATE: one gate of DIR, isolated.
make_gate() {
	(cd "$1" && clean_run yes "$rungocache" "$rungomod" "$run/home" "$run/tmp" make SHELL=/bin/sh MAKEFLAGS= --no-print-directory "$2")
}

# run_gates DIR: the gates the base's Makefile lists (`make gates`), one at a time, each one's exit status observed here
# by the judge itself, so which gate failed never comes from anything the run printed. Sets failedgates and gatereport (the
# end of the output of each failed gate, taken as soon as that gate ended). Without such a list the base's `make check`
# is run whole and the end of its output is all that can be shown.
failedgates=""
gatereport=""
# gate_touched: set by the first gate after which a protected file is not what the base has, or the module cache does not verify.
# The run stops there: a later gate could otherwise put it back before the end.
gate_touched=""
run_gates() {
	seed_modcache
	pg_up "$1"
	if run_gates_in "$1"; then rg_result=0; else rg_result=$?; fi
	pg_down
	return "$rg_result"
}
run_gates_in() {
	rg_dir="$1"
	if [ -z "$gatelist" ]; then
		if make_check "$rg_dir" >"$state/verdict.log" 2>&1; then rg_status=0; else rg_status=$?; fi
		san <"$state/verdict.log"
		if [ "$rg_status" -ne 0 ]; then
			failedgates="(not listed by the base's Makefile)"
			gatereport="  the base's Makefile has no \`gates\` target, so the gates cannot be told apart; the end of the output of make check:
$(tail -n 40 "$state/verdict.log" | san)"
		fi
		return "$rg_status"
	fi
	rg_all=0
	for rg_gate in $gatelist; do
		echo "== $rg_gate"
		if make_gate "$rg_dir" "$rg_gate" >"$state/gate.log" 2>&1; then rg_status=0; else rg_status=$?; fi
		san <"$state/gate.log"
		# After EACH gate: the protected files are still the base's, and the module cache still verifies (inside the sandbox). The
		# first difference ends the run.
		if rg_touched="$(protected_intact "$rg_dir" "$expected")"; then :; else
			gate_touched="the gates changed a protected path while they ran: $rg_touched (after gate $rg_gate)"
			return 1
		fi
		if ! modules_verify "$rg_dir" >"$state/modules.log" 2>&1; then
			gate_touched="the module cache no longer verifies against go.sum after gate $rg_gate ran: $(tr '\n' ' ' <"$state/modules.log")"
			return 1
		fi
		if [ "$rg_status" -ne 0 ]; then
			rg_all=1
			failedgates="$failedgates $rg_gate"
			gatereport="$gatereport
  gate $rg_gate failed:
$(tail -n 30 "$state/gate.log" | san)"
		fi
	done
	return "$rg_all"
}

# protected_intact TREE EXPECTED: every protected file of the base is in TREE with the base's content and mode, and
# no file was added under a protected directory. Prints the first path that is not. EXPECTED is the judge's list, held
# in a variable; nothing here reads a file the run could have written.
protected_intact() {
	pi_tree="$1"
	pi_expected="$2"
	(
		cd "$pi_tree"
		printf '%s\n' "$pi_expected" | while IFS="$tab" read -r path meta; do
			[ -n "$path" ] || continue
			mode="${meta% *}"
			sha="${meta#* }"
			if [ "$mode" = 120000 ]; then
				[ -L "$path" ] && [ "$(printf '%s' "$(readlink "$path")" | g hash-object --stdin)" = "$sha" ] || { echo "$path"; exit 1; }
				continue
			fi
			if [ -L "$path" ] || [ ! -f "$path" ] || [ "$(g hash-object --no-filters -- "$path" 2>/dev/null)" != "$sha" ]; then
				echo "$path"
				exit 1
			fi
			if [ "$mode" = 100755 ]; then [ -x "$path" ] || { echo "$path (mode)"; exit 1; }; else [ ! -x "$path" ] || { echo "$path (mode)"; exit 1; }; fi
		done || exit 1
		printf '%s\n' "$prot" | while IFS= read -r entry; do
			case "$entry" in
			*/)
				[ -d "${entry%/}" ] || continue
				# Held in variables, never in files: a write that fails cannot leave an old list to compare with.
				pi_actual="$(find "${entry%/}" ! -type d | LC_ALL=C sort)" || { echo "$entry (listing)"; exit 1; }
				pi_wanted="$(printf '%s\n' "$pi_expected" | cut -f1 | awk -v e="$entry" 'index($0, e) == 1' | LC_ALL=C sort)" || { echo "$entry (listing)"; exit 1; }
				if [ "$pi_actual" != "$pi_wanted" ]; then
					pi_first="$(printf '%s\n' "$pi_actual" | LC_ALL=C grep -vxF -e "$pi_wanted" | head -n 1)"
					echo "${pi_first:-$entry}"
					exit 1
				fi
				;;
			esac
		done || exit 1
	)
}

verdict=none
reason=""
# failkind says why the verdict is a failure: gates (the base's gates ran and failed) or integrity (the inputs were
# refused, or something the gates ran changed what the judge trusts). Only a failure of the gates can be approved
# despite the base verdict, and only for a change that extends the protected set.
failkind=""
expected="$(entries "$base")"
# Everything that must exist before any code of the change runs is made here, once (the tools, the warm build cache, the
# gate list, the PostgreSQL service address): nothing below the marker calls it again.
if [ "$bootstrap" = yes ]; then
	trusted_step
	toolsmanifest="$(manifest "$toolstore")"
fi
if [ "$bootstrap" = no ]; then
	# ---- 2. the scratch tree ------------------------------------------------------------------------------------
	lstree "$head" | select_paths other >"$state/head-other.txt"
	# Refused outright, because a tool or the Go command would discover or skip them:
	#  - symlinks and submodules, which could point out of the tree;
	#  - another makefile, which make would read instead of the base's;
	#  - any dot-file or dot-directory (the protected ones are the base's own, so none is allowed beside them: this is
	#    the one closed list), and the configuration files tools discover without a dot (staticcheck.conf, go.work,
	#    gitleaks.toml);
	#  - a go.mod or go.sum anywhere but the root, and a directory the gates skip by name.
	odd="$(awk -F '\t' '
		{
			split($1, meta, " "); mode = meta[1]; path = $2
			n = split(path, parts, "/"); leaf = tolower(parts[n])
			if (mode == "120000" || mode == "160000") { print "a symlink or submodule: " path; exit }
			if (leaf == "makefile" || leaf == "gnumakefile" || leaf == "makefile.in") { print "another makefile: " path; exit }
			if (leaf == "staticcheck.conf" || leaf == "go.work" || leaf == "go.work.sum" || leaf == "gitleaks.toml") { print "a configuration file a tool would discover: " path; exit }
			if ((leaf == "go.mod" || leaf == "go.sum") && n > 1) { print "a nested module: " path; exit }
			for (i = 1; i <= n; i++) {
				if (substr(parts[i], 1, 1) == ".") { print "a dot-file or dot-directory that no protected path names: " path; exit }
				if (parts[i] == "node_modules" || parts[i] == "vendor" || parts[i] == "third_party" || parts[i] == "bin") { print "a directory the gates skip by name: " path; exit }
			}
		}' "$state/head-other.txt")"
	[ -n "$odd" ] || odd="$(g show "$head:go.mod" | awk '/^[ \t]*(replace|exclude|retract|godebug)([ \t(]|$)/ { print "go.mod has a " $1 " directive"; exit }')"
	if [ -n "$odd" ]; then
		verdict=fail
		failkind=integrity
		reason="$odd"
		echo "judge: refused: $(safe "$reason")" >&2
	else
		trusted_step
		toolsmanifest="$(manifest "$toolstore")"
		{ lstree "$head" | select_paths other; lstree "$base" | select_paths protected; } |
			awk -F '\t' '{ split($1, a, " "); print a[1] " " a[3] "\t" $2 }' |
			GIT_INDEX_FILE="$state/idx" g update-index --add --index-info
		fresh_run
		checkout "$state/idx" "$run/verdict"
		prepare "$run/verdict" "$toolstore"
		modules_ok "$run/verdict" "$gomodcache" || die "the module cache does not verify against go.sum: $(tr '\n' ' ' <"$state/modules.log")"
		# ==== FIRST JUDGED RUN: from here on everything a run wrote is hostile (docs/gates.md, "After a run") ====
		echo "judge: verdict: the gates of $baseref run over its protected files and the change's others"
		if run_gates "$run/verdict"; then
			verdict=pass
		else
			verdict=fail
			failkind=gates
			reason="the gates of the base failed"
		fi
		if touched="$(protected_intact "$run/verdict" "$expected")" && [ "$(entries "$base")" = "$expected" ]; then :; else
			verdict=fail
			failkind=integrity
			reason="the gates changed a protected path while they ran: $touched"
		fi
		if [ "$(manifest "$toolstore")" != "$toolsmanifest" ]; then
			verdict=fail
			failkind=integrity
			reason="a gate tool changed while the gates ran"
		fi
		if [ -n "$gate_touched" ]; then
			verdict=fail
			failkind=integrity
			reason="$gate_touched"
		fi
		if [ -s "$state/survivors" ]; then
			verdict=fail
			failkind=integrity
			reason="the change left a process running"
		fi
	fi
fi

# ---- 4. a change to a protected path ---------------------------------------------------------------------------
own=skipped
approval=no
compared=no
cmpstatus=0
if [ "$bootstrap" = yes ] || [ -n "$changed" ]; then
	approval=yes
	echo "judge: the change touches the protected set:"
	printf '%s\n' "$changed" | sed '/^$/d' | san
fi
comparelog=""
loosened=no
if [ "$bootstrap" = yes ] || { [ -n "$changed" ] && [ "$failkind" != integrity ]; }; then
	# (a) the change's own gates, in its own checkout, with a writable copy of the tools.
	# A run of its own: new directories and caches, nothing of the verdict run in them.
	fresh_run
	seed_modcache
	cp -a "$toolstore" "$run/tools-own"
	index_of "$head" "$state/ihead"
	checkout "$state/ihead" "$run/own"
	prepare "$run/own" "$run/tools-own"
	echo "judge: the change's own gates (information, but they must pass too):"
	pg_up "$run/own"
	if make_check "$run/own" >"$state/own.log" 2>&1; then own=pass; else own=fail; fi
	pg_down
	san <"$state/own.log"
	# The tools are checked again after this run too: with no sandbox it could have written to them.
	if [ "$(manifest "$toolstore")" != "$toolsmanifest" ]; then
		own=fail
		if [ "$bootstrap" = no ]; then
			verdict=fail
			failkind=integrity
			reason="a gate tool changed while the change's own gates ran"
		fi
		echo "judge: a gate tool changed while the change's own gates ran" >&2
	fi
	# (b) what the change loosened, by the base's comparison tool (verified just above, with the other tools), over fresh
	# checkouts of the two TREES made here, never over the directories the runs used. Information only.
	if [ "$bootstrap" = no ] && [ "$failkind" != integrity ] && [ -x "$toolstore/bin/protect" ] && g rev-parse --verify --quiet "$base:tools/protect" >/dev/null; then
		index_of "$base" "$state/icbase"
		checkout "$state/icbase" "$state/cmp-base" plain
		checkout "$state/ihead" "$state/cmp-head" plain
		compared=yes
		# The tool says 0 when nothing is loosened, 1 when something is, and 2 when it could not read a tree: a read error is its own
		# finding, never a loosening.
		cmpstatus=0
		comparelog="$(cd "$state" && clean_run no "$state/gocache" "$gomodcache" "$state/home" "$state/tmp" "$toolstore/bin/protect" "$state/cmp-base" "$state/cmp-head" 2>&1)" || cmpstatus=$?
		case "$cmpstatus" in
		0) loosened=no ;;
		1) loosened=yes ;;
		*) compared=failed ;;
		esac
	fi
fi
# Anything the change's protected files differ in beyond the one documentation page is something the comparison alone
# cannot clear: it never says "no gate was loosened" then.
beyonddocs="$(printf '%s\n' "$changed" | sed '/^$/d; /^docs\/gates\.md$/d')"
show_comparison() {
	echo "judge: what was loosened (information only, never the verdict):"
	if [ "$compared" = failed ]; then
		echo "  the comparison could not read the trees (status $cmpstatus); it makes no claim either way. Its output:"
		printf '%s\n' "$comparelog" | san
		return 0
	fi
	if [ "$compared" != yes ]; then
		echo "  the comparison did not run"
		return 0
	fi
	if [ -n "$beyonddocs" ]; then
		printf '%s\n' "$comparelog" | grep -v 'no gate was loosened' | san
		if [ "$loosened" = no ]; then
			echo "  the comparison found no loosening it knows how to recognise, but protected files differ beyond docs/gates.md: it makes no claim that the gates are unloosened. Read the full diff of the protected paths."
		else
			echo "  the comparison found the loosening listed above"
		fi
	else
		printf '%s\n' "$comparelog" | san
	fi
}
# Any process a run left behind, found by its token and killed, makes the verdict an integrity failure, never an approval.
reap
if [ -s "$state/survivors" ]; then
	if [ "$bootstrap" = no ]; then
		verdict=fail
		failkind=integrity
		reason="the change left a process running"
	fi
	own=fail
fi
# A comparison that could not read the trees is a failure of its own, never a loosening and never silence.
if [ "$compared" = failed ] && [ "$bootstrap" = no ]; then
	verdict=fail
	failkind=integrity
	reason="the comparison of the protected files could not run: its tool could not read the trees (status $cmpstatus)"
	own=fail
fi

# A change that extends the protected set and needs the extension may fail the gates of the base (the base cannot
# know the new rule home it relies on). Then, and only then, the owner may approve it despite the base verdict:
# a protected path changed, the base's gates ran and failed (not an input refused, not a tampered run), the change's
# own gates pass, and the comparison of the gate files ran.
despite=no
if [ "$bootstrap" = no ] && [ "$verdict" = fail ] && [ "$failkind" = gates ] && [ "$approval" = yes ] && [ "$own" = pass ] && [ "$compared" = yes ]; then
	despite=yes
fi

# finish STATUS: the very last action. Survivors are dealt with once more, then the summary and the diff file are written
# and the judge exits. The summary is a convenience for people: the exit status, and the diff the platform computes
# itself from the two commits, are the only evidence.
finish() {
	fin_status="$1"
	reap
	if [ -s "$state/survivors" ] && [ "$fin_status" -ne 1 ]; then
		echo "judge: the change left a process running" >&2
		verdict=fail
		despite=no
		fin_status=1
	fi
	mkdir -p "$root/bin"
	if [ -n "$ownerview" ]; then printf '%s\n' "$ownerview" >"$root/bin/judge-owner-view.diff" || { echo "judge: the owner view could not be written" >&2; exit 1; }; fi
	{
		printf '{\n  "verdict": "%s",\n  "own_check": "%s",\n  "bootstrap": "%s",\n  "approval_required": "%s",\n  "approve_despite_failing_base": "%s",\n' "$verdict" "$own" "$bootstrap" "$approval" "$despite"
		printf '  "base": "%s",\n  "head": "%s",\n  "protected_changed": [' "$base" "$head"
		printf '%s' "$(printf '%s\n' "$changed" | sed '/^$/d' | cat -v | sed 's/[\\"]/?/g; s/.*/"&"/' | paste -sd, -)"
		printf ']\n}\n'
	} >"$root/bin/judge-summary.json" || { echo "judge: the summary could not be written" >&2; exit 1; }
	cleanup
}

# fail MESSAGE: a failure, said through the sanitiser.
fail() {
	echo "judge: $(safe "$*")" >&2
	finish 1
	exit "$fin_status"
}

# need_sandbox: an outcome that asks for the owner's approval is only given when the run was isolated by a sandbox, whose
# process namespace guarantees that nothing the run started outlives it. Without one, a process that changed its own
# environment could not be found afterwards.
need_sandbox() {
	# The owner view is printed even when the outcome cannot be given, so a run with no sandbox still shows (and its tests still check)
	# everything the owner would be asked to decide on.
	[ "$sandbox" = bwrap ] || { despite=no; print_owner_view; fail "approval outcomes (3 and 4) need the sandbox, and this run had none: a process the run left behind cannot be ruled out"; }
}

# print_owner_view: everything the owner decides on, from the variables computed before any run, every line of it that
# comes from the change made visible and prefixed with "| ".
print_owner_view() {
	echo "judge: BEGIN OWNER VIEW $viewtoken"
	echo "judge: every protected path the change touches:"
	printf '%s\n' "$changed" | sed '/^$/d' | san
	echo "judge: the full content diff of those paths, base against head, $ownerlines lines, not truncated (also written to bin/judge-owner-view.diff):"
	printf '%s\n' "$ownerview" | san
	echo "judge: end of the full diff ($ownerlines lines)"
	echo "judge: quality/rules.json, every line removed or added (a new home or an exception is a line here):"
	if [ -n "$rulesview" ]; then printf '%s\n' "$rulesview" | san; else echo "  (no line differs)"; fi
	show_comparison
	echo "judge: END OWNER VIEW $viewtoken"
}

if [ "$despite" = yes ]; then
	need_sandbox
	echo "judge: ================================================================================"
	echo "judge: OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING"
	echo "judge: never merge this automatically: it needs an explicit approve-despite action by the owner"
	echo "judge: ================================================================================"
	echo "judge: the gates of the base that failed (their exit statuses were observed by the judge), with the end of each output:$failedgates"
	printf '%s\n' "$gatereport"
	print_owner_view
	echo "judge: OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING (bin/judge-summary.json)"
	finish 4
	exit "$fin_status"
fi
if [ "$bootstrap" = no ] && [ "$verdict" != pass ]; then
	if [ -n "$failedgates" ]; then
		echo "judge: the gates of the base that failed, by the exit statuses the judge observed:$failedgates" >&2
		printf '%s\n' "$gatereport" >&2
	fi
	fail "FAIL: $reason"
fi
if [ "$own" = fail ]; then
	fail "FAIL: the change's own gates failed"
fi
if [ "$approval" = yes ]; then
	need_sandbox
	print_owner_view
	echo "judge: OWNER APPROVAL REQUIRED: the verdict is $verdict and the protected paths above changed (bin/judge-summary.json)"
	finish 3
	exit "$fin_status"
fi
echo "judge: pass: no protected path changed and the gates of the base pass"
finish 0
exit "$fin_status"
