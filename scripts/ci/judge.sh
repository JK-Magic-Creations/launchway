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
cache="${HOME:-/var/tmp}/.cache/launchway-judge"
mkdir -p "$cache"
state="$(mktemp -d "$cache/state.XXXXXX")"
run="$(mktemp -d)"
# rungocache: the Go build cache of this run alone. It starts as a copy of a warm cache that only the trusted step
# writes and is thrown away with the run, so nothing a run writes to a cache is ever read by another run. (It sits
# beside the warm cache so that the copy can share blocks.)
rungocache="$(mktemp -d "$cache/gocache-run.XXXXXX")"
cleanup() {
	if chmod -R u+w "$state" "$run" "$rungocache" 2>/dev/null; then :; fi
	rm -rf "$state" "$run" "$rungocache"
}
trap cleanup EXIT HUP INT TERM
mkdir -p "$run/tmp" "$run/home" "$state/home" "$state/tmp"

tab="$(printf '\t')"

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

# ---- environment of every run ---------------------------------------------------------------------------------
gomodcache="$(go env GOMODCACHE)"
goroot="$(go env GOROOT)"
gobin="$(command -v go)" || die "go is not installed"
gopath="$(dirname "$gobin")"
mkdir -p "$gomodcache"

sandbox=none
if [ "${JUDGE_SANDBOX:-auto}" != none ] && command -v bwrap >/dev/null 2>&1 && bwrap --ro-bind / / --unshare-pid true 2>/dev/null; then
	sandbox=bwrap
fi
echo "judge: the run is isolated with: $sandbox"

# isolate COMMAND...: the command runs where it can write only the run's own directories, its own build cache and the module cache, with a
# private /tmp, no home directory, and nothing left running afterwards: a sandbox when there is one, otherwise a new
# session whose whole process group is killed when the command ends.
isolate() {
	if [ "$sandbox" = bwrap ]; then
		bwrap --die-with-parent --new-session --unshare-pid --unshare-ipc --unshare-uts \
			--ro-bind / / --dev /dev --proc /proc --tmpfs /tmp --tmpfs "${HOME:-/tmp}" \
			--ro-bind "$goroot" "$goroot" --ro-bind "$gopath" "$gopath" --ro-bind "$cache" "$cache" \
			--bind "$run" "$run" --bind "$rungocache" "$rungocache" --bind "$gomodcache" "$gomodcache" \
			"$@"
		return
	fi
	status=0
	setsid "$@" &
	pid=$!
	wait "$pid" || status=$?
	# Anything the command left running is in its group; this kills it.
	if kill -KILL -- "-$pid" 2>/dev/null; then :; fi
	return "$status"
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
	set -- env -i "PATH=$gopath:/usr/local/bin:/usr/bin:/bin" "HOME=$cr_home" "TMPDIR=$cr_tmp" "GOTMPDIR=$cr_tmp" \
		"GOCACHE=$cr_gocache" "GOMODCACHE=$cr_gomod" "GOTOOLCHAIN=${GOTOOLCHAIN:-local}" "GOWORK=off" "LC_ALL=C.UTF-8" \
		"GIT_CONFIG_NOSYSTEM=1" "GIT_CONFIG_GLOBAL=/dev/null" "LAUNCHWAY_JUDGE=1" "$@"
	if [ "$cr_isolated" = yes ]; then isolate "$@"; else "$@"; fi
}

# checkout INDEX DIR [git]: the files of an index into DIR, with no attribute, filter or conversion honoured. By
# default DIR is a repository too (the secrets gate reads history): a fresh one, holding the base and the head.
checkout() {
	mkdir -p "$2"
	if [ "${3:-git}" = git ]; then
		g init -q "$2"
	fi
	GIT_INDEX_FILE="$1" g --git-dir="$gitdir" --work-tree="$2" checkout-index -a -f -q
	if [ "${3:-git}" = git ]; then
		g -C "$2" fetch -q --no-tags "$gitdir" "$head:refs/heads/change" "$base:refs/heads/main"
		g -C "$2" symbolic-ref HEAD refs/heads/change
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
		bt_key="$(g rev-parse "$rulesrev:Makefile")-$(g rev-parse --quiet --verify "$rulesrev:scripts" || echo none)-$(g rev-parse --quiet --verify "$rulesrev:tools" || echo none)"
		if [ "$sandbox" = bwrap ]; then toolstore="$cache/tools/$bt_key"; else toolstore="$state/tools"; fi
		if [ ! -e "$toolstore/.complete" ]; then
			echo "judge: building the gate tools (a trusted step, before any code of the change runs)"
			rm -rf "$toolstore"
			mkdir -p "$toolstore"
			ln -sfn "$toolstore" "$bt_tree/bin/tools"
			(cd "$bt_tree" && clean_run no "$bt_gocache" "$bt_gomod" "$state/home" "$state/tmp" \
				make SHELL=/bin/sh MAKEFLAGS= --no-print-directory tools) || die "the gate tools could not be built"
			: >"$toolstore/.complete"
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
	if (cd "$bt_tree" && make --no-print-directory -n warm >/dev/null 2>&1); then
		bt_warm_key="$(g rev-parse "$rulesrev:go.mod")-$(g rev-parse --quiet --verify "$rulesrev:go.sum" || echo none)"
		if [ "$sandbox" = bwrap ]; then warmcache="$cache/gocache-warm/$bt_warm_key"; else warmcache="$state/gocache-warm"; fi
		mkdir -p "$warmcache"
		echo "judge: warming the build cache (a trusted step)"
		(cd "$bt_tree" && clean_run no "$warmcache" "$bt_gomod" "$state/home" "$state/tmp" \
			make SHELL=/bin/sh MAKEFLAGS= --no-print-directory warm) || die "the build cache could not be warmed from the base"
		cp -a --reflink=auto "$warmcache/." "$rungocache/"
	fi
}

# manifest DIR: the hash of every file and link of a directory.
manifest() { (cd "$1" && find . \( -type f -o -type l \) -print0 | LC_ALL=C sort -z | xargs -0r sha256sum 2>&1); }

# modules_ok DIR: the module cache holds exactly what the tree's go.sum says; run before and after the gates.
modules_ok() {
	(cd "$1" && clean_run no "$state/gocache" "$gomodcache" "$state/home" "$state/tmp" go mod download && \
		clean_run no "$state/gocache" "$gomodcache" "$state/home" "$state/tmp" go mod verify) >"$state/modules.log" 2>&1
}

# make_check DIR TOOLS: the gates of DIR, isolated. TOOLS is linked in as bin/tools.
make_check() {
	(
		cd "$1"
		mkdir -p bin
		ln -s "$2" bin/tools
		clean_run yes "$rungocache" "$gomodcache" "$run/home" "$run/tmp" make SHELL=/bin/sh MAKEFLAGS= --no-print-directory check
	)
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
				find "${entry%/}" ! -type d | LC_ALL=C sort >"$state/actual.txt"
				printf '%s\n' "$pi_expected" | cut -f1 | awk -v e="$entry" 'index($0, e) == 1' | LC_ALL=C sort >"$state/wanted.txt"
				if ! cmp -s "$state/actual.txt" "$state/wanted.txt"; then
					LC_ALL=C comm -3 "$state/actual.txt" "$state/wanted.txt" | head -1 | tr -d '\t'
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
		echo "judge: refused: $reason" >&2
	else
		trusted_step
		toolsmanifest="$(manifest "$toolstore")"
		{ lstree "$head" | select_paths other; lstree "$base" | select_paths protected; } |
			awk -F '\t' '{ split($1, a, " "); print a[1] " " a[3] "\t" $2 }' |
			GIT_INDEX_FILE="$state/idx" g update-index --add --index-info
		checkout "$state/idx" "$run/verdict"
		modules_ok "$run/verdict" || die "the module cache does not verify against go.sum: $(tr '\n' ' ' <"$state/modules.log")"
		echo "judge: verdict: the gates of $baseref run over its protected files and the change's others"
		if make_check "$run/verdict" "$toolstore" >"$state/verdict.log" 2>&1; then
			verdict=pass
		else
			verdict=fail
			failkind=gates
			reason="the gates of the base failed"
		fi
		cat "$state/verdict.log"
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
		if ! modules_ok "$run/verdict"; then
			verdict=fail
			failkind=integrity
			reason="the module cache no longer verifies against go.sum after the gates ran"
		fi
	fi
fi

# ---- 4. a change to a protected path ---------------------------------------------------------------------------
own=skipped
approval=no
compared=no
if [ "$bootstrap" = yes ] || [ -n "$changed" ]; then
	approval=yes
	echo "judge: the change touches the protected set:"
	printf '%s\n' "$changed" | sed 's/^/  /'
fi
if [ "$bootstrap" = yes ] || { [ -n "$changed" ] && [ "$failkind" != integrity ]; }; then
	# (a) the change's own gates, in its own checkout, with a writable copy of the tools.
	trusted_step
	cp -a "$toolstore" "$run/tools-own"
	index_of "$head" "$state/ihead"
	checkout "$state/ihead" "$run/own"
	echo "judge: the change's own gates (information, but they must pass too):"
	if make_check "$run/own" "$run/tools-own"; then own=pass; else own=fail; fi
	# (b) what the change loosened, by comparison, with the base's comparison tool: information only.
	if [ "$bootstrap" = no ] && [ -x "$toolstore/bin/protect" ] && [ -d "$run/own/tools/protect" ] && [ -d "$run/verdict" ]; then
		echo "judge: what was loosened (information only, never the verdict):"
		compared=yes
		if (cd "$run/verdict" && clean_run yes "$rungocache" "$gomodcache" "$run/home" "$run/tmp" "$toolstore/bin/protect" "$run/verdict" "$run/own") >"$state/compare.log" 2>&1; then
			cat "$state/compare.log"
			echo "judge: the comparison found nothing loosened"
		else
			cat "$state/compare.log"
			echo "judge: the comparison found the loosening listed above (information only)"
		fi
	fi
fi

# A change that extends the protected set and needs the extension may fail the gates of the base (the base cannot
# know the new rule home it relies on). Then, and only then, the owner may approve it despite the base verdict:
# a protected path changed, the base's gates ran and failed (not an input refused, not a tampered run), the change's
# own gates pass, and the comparison of the gate files ran.
despite=no
if [ "$bootstrap" = no ] && [ "$verdict" = fail ] && [ "$failkind" = gates ] && [ "$approval" = yes ] && [ "$own" = pass ] && [ "$compared" = yes ]; then
	despite=yes
fi

# ---- (c) the summary and the exit status -------------------------------------------------------------------------
# The summary is a convenience for people. The platform must recompute the protected diff itself and act on the exit status.
mkdir -p "$root/bin"
{
	printf '{\n  "verdict": "%s",\n  "own_check": "%s",\n  "bootstrap": "%s",\n  "approval_required": "%s",\n  "approve_despite_failing_base": "%s",\n' "$verdict" "$own" "$bootstrap" "$approval" "$despite"
	printf '  "base": "%s",\n  "head": "%s",\n  "protected_changed": [' "$base" "$head"
	printf '%s' "$(printf '%s\n' "$changed" | sed '/^$/d; s/.*/"&"/' | paste -sd, -)"
	printf ']\n}\n'
} >"$root/bin/judge-summary.json"

if [ "$despite" = yes ]; then
	echo "judge: ================================================================================"
	echo "judge: OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING"
	echo "judge: never merge this automatically: it needs an explicit approve-despite action by the owner"
	echo "judge: ================================================================================"
	echo "judge: the gates of the base that failed, with the end of each log:"
	failedgates="$(sed -n 's/^make check: FAILED://p' "$state/verdict.log" | tail -n 1)"
	if [ -z "$failedgates" ]; then
		tail -n 30 "$state/verdict.log" | sed 's/^/    /'
	fi
	for gate in $failedgates; do
		echo "  gate $gate:"
		awk -v g="$gate" '$0 == "== " g { on = 1; next } /^== / { on = 0 } on { print }' "$state/verdict.log" | tail -n 30 | sed 's/^/    /'
	done
	echo "judge: the protected paths the change touches (path, mode, content):"
	printf '%s\n' "$changed" | sed '/^$/d; /(/d' | while IFS= read -r path; do
		echo "  $path"
		g diff --no-renames --raw --numstat "$base" "$head" -- "$path" | sed 's/^/    /'
	done
	echo "judge: the comparison of the gate files:"
	sed 's/^/    /' "$state/compare.log"
	echo "judge: new or changed lines of quality/rules.json (a new home or exception shows as a line with \"home\" or an exception):"
	g diff -U0 "$base" "$head" -- quality/rules.json | sed -n 's/^+\([^+].*\)$/    \1/p' | head -n 200
	echo "judge: OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING (bin/judge-summary.json)"
	exit 4
fi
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
