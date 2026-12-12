package archtest

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The judge's rule for what happens after judged code has run: nothing the code could write is executed, used as a working
// directory, configuration, cache or environment by a program that runs outside the sandbox, or parsed by anything but plain
// file reads in the judge's shell. The tests in this file read scripts/ci/judge.sh and fail when a line breaks the rule.

const judgeMarker = "FIRST JUDGED RUN"

var (
	funcStart  = regexp.MustCompile(`^([a-z_]+)\(\) \{(.*)$`)
	gitCommand = regexp.MustCompile("(^|[|;&(`]|\\$\\()\\s*(exec\\s+)?(env\\s+\\S+=\\S+\\s+)*git\\s")
	runPath    = regexp.MustCompile(`\$run\b|\$\{run\}|\$rungocache|\$rungomod|\$pi_tree`)
	bareGo     = regexp.MustCompile(`(^|[\s(;&|"'=])go (env|mod|build|test|version|install|list|run|vet)\b`)
	// a program started on a path or a name of a run: a command word in command position
	runCommand = regexp.MustCompile(`(^|[;&|(]|\$\()\s*(exec\s+)?(sh|bash|dash|make|go|eval|env|xargs|python3?|perl|node|\./\S+)\s`)
	// a variable made to hold a run's directory, so that a later line can use it by another name
	runAlias = regexp.MustCompile(`(^|[;&|(\s])[A-Za-z_]+=("|\$\()?\$\{?(run|rungocache|rungomod|pi_tree)\b`)
	runFor   = regexp.MustCompile(`\bfor\s+[a-z_]+\s+in\b.*(\$run\b|\$rungocache|\$rungomod)`)
	callWord = regexp.MustCompile(`[a-z_]+`)
)

// judgeFunc is one function of the script: its name, and the lines of its body with their numbers in the file.
type judgeFunc struct {
	name  string
	start int
	end   int
}

// judgeText is the script cut into functions and top-level lines.
type judgeText struct {
	lines []string
	funcs map[string]judgeFunc
	owner []string // the function a line is in, or "" at top level
}

func parseJudge(text string) judgeText {
	j := judgeText{lines: strings.Split(text, "\n"), funcs: map[string]judgeFunc{}}
	j.owner = make([]string, len(j.lines))
	open := ""
	for i, line := range j.lines {
		if open == "" {
			if m := funcStart.FindStringSubmatch(line); m != nil {
				f := judgeFunc{name: m[1], start: i, end: i}
				if strings.HasSuffix(strings.TrimSpace(m[2]), "}") {
					j.funcs[m[1]] = f
					j.owner[i] = m[1]
					continue
				}
				open = m[1]
				j.funcs[m[1]] = f
				j.owner[i] = m[1]
			}
			continue
		}
		j.owner[i] = open
		if line == "}" {
			f := j.funcs[open]
			f.end = i
			j.funcs[open] = f
			open = ""
		}
	}
	return j
}

func isComment(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), "#") }

// afterRun is the set of lines that can run once a judged run has started: the top-level lines below the marker, and every
// function they call, however deep.
func (j judgeText) afterRun() map[int]bool {
	marker := -1
	for i, line := range j.lines {
		if strings.Contains(line, judgeMarker) && isComment(line) {
			marker = i
		}
	}
	lines := map[int]bool{}
	if marker < 0 {
		return lines
	}
	queue := []string{}
	seen := map[string]bool{}
	visit := func(text string) {
		for _, w := range callWord.FindAllString(text, -1) {
			if _, ok := j.funcs[w]; ok && !seen[w] {
				seen[w] = true
				queue = append(queue, w)
			}
		}
	}
	for i := marker + 1; i < len(j.lines); i++ {
		if j.owner[i] == "" && !isComment(j.lines[i]) {
			lines[i] = true
			visit(j.lines[i])
		}
	}
	for len(queue) > 0 {
		f := j.funcs[queue[0]]
		queue = queue[1:]
		for i := f.start; i <= f.end; i++ {
			lines[i] = true
			if !isComment(j.lines[i]) {
				visit(j.lines[i])
			}
		}
	}
	return lines
}

// the functions that may name a run directory: each reads it with plain file reads or runs a command inside the sandbox.
func runDirFunction(name string) bool {
	switch name {
	case "protected_intact", "fresh_run", "seed_modcache", "cleanup", "make_check", "make_gate", "isolate", "prepare", "run_gates", "run_gates_in", "checkout", "modules_verify":
		return true
	}
	return false
}

// sandboxWrapper: the functions whose whole job is to start one command inside the sandbox, in a run's tree.
func sandboxWrapper(owner string) bool {
	return owner == "make_check" || owner == "make_gate" || owner == "modules_verify"
}

func runDirTopLevel(line string) bool {
	for _, ok := range []string{"clean_run yes", "fresh_run", "checkout ", "prepare ", "pg_up ", "modules_verify ", "make_check ", "run_gates ", "protected_intact ", `cp -a "$toolstore" "$run/tools-own"`, "modules_ok "} {
		if strings.Contains(line, ok) {
			return true
		}
	}
	return false
}

// gitFindings: no line says `git` as a command except the two functions that wrap it.
func (j judgeText) gitFindings() []string {
	var out []string
	for i, line := range j.lines {
		if isComment(line) || j.owner[i] == "g" || j.owner[i] == "gn" {
			continue
		}
		if gitCommand.MatchString(line) {
			out = append(out, fmt.Sprintf("judge.sh:%d: git is run by name: use g (the judge's own repository) or gn (a repository the judge just made): %s", i+1, strings.TrimSpace(line)))
		}
	}
	return out
}

// after-run findings: the rule itself.
func (j judgeText) afterRunFindings() []string {
	after := j.afterRun()
	if len(after) == 0 {
		return []string{"judge.sh has no `" + judgeMarker + "` comment, so the rule cannot be applied"}
	}
	var out []string
	for i, line := range j.lines {
		if !after[i] || isComment(line) {
			continue
		}
		out = append(out, j.lineFindings(i, line)...)
	}
	return out
}

func (j judgeText) lineFindings(i int, line string) []string {
	owner := j.owner[i]
	var out []string
	bad := func(why string) {
		out = append(out, fmt.Sprintf("judge.sh:%d (after a run): %s: %s", i+1, why, strings.TrimSpace(line)))
	}
	repositoryFindings(line, owner, bad)
	commandFindings(line, owner, bad)
	return out
}

// repositoryFindings: only the judge's own repository, and nothing before the first run again.
func repositoryFindings(line, owner string, bad func(string)) {
	for _, pre := range []string{"trusted_step", "owner_view", "modules_ok"} {
		if regexp.MustCompile(`(^|[\s(;&|"'$])`+pre+`\b`).MatchString(line) && owner != pre {
			bad(pre + " is for before the first run: it runs commands on trees and caches no run has touched")
		}
	}
	if strings.Contains(line, "$gitdir") || (strings.Contains(line, "--git-dir=") && owner != "g") {
		bad("the repository the checkout came from, or any other than the judge's own, is read")
	}
	if regexp.MustCompile(`(^|[\s(;&|"'$])gn\s`).MatchString(line) && owner != "checkout" {
		bad("gn is for a directory the judge has just made: only checkout may use it")
	}
	if regexp.MustCompile(`\bg\s+-C\b`).MatchString(line) {
		bad("g -C works in a directory: after a run only the judge's own repository is used")
	}
}

// commandFindings: programs that run outside the sandbox, and what they may be given.
func commandFindings(line, owner string, bad func(string)) {
	if strings.Contains(line, "clean_run no") && (runPath.MatchString(line) || !strings.Contains(line, `cd "$state"`)) {
		bad("a command run outside the sandbox must run from the judge's state directory and may not name a run's directory or cache")
	}
	if bareGo.MatchString(line) && !strings.Contains(line, "clean_run ") && !strings.Contains(line, "die ") && !strings.Contains(line, "echo ") {
		bad("go is only run through clean_run")
	}
	if runPath.MatchString(line) && !runDirFunction(owner) && !runDirTopLevel(line) {
		bad("a run's directory is named outside a sandbox wrapper or a function that only reads files")
	}
	aliasFindings(line, owner, bad)
	if regexp.MustCompile(`(^|[;&|(]|\$\()\s*(\.|source)\s`).MatchString(line) {
		bad("a file is sourced after a run")
	}
}

// aliasFindings: a program started on a run's directory outside the sandbox wrappers, and a run's directory held under another name.
func aliasFindings(line, owner string, bad func(string)) {
	if runPath.MatchString(line) && runCommand.MatchString(line) && !sandboxWrapper(owner) {
		bad("a program is started on a run's directory outside the sandbox wrappers (make_check, make_gate, modules_verify)")
	}
	if (runAlias.MatchString(line) || runFor.MatchString(line)) && owner != "fresh_run" && owner != "cleanup" {
		bad("a run's directory is copied into another name, so a later line could use it unseen")
	}
}

// readerFindings: the function that reads a run's tree uses nothing but plain reads and the judge's own git.
func (j judgeText) readerFindings() []string {
	f, ok := j.funcs["protected_intact"]
	if !ok {
		return []string{"judge.sh has no protected_intact"}
	}
	forbidden := regexp.MustCompile(`(^|[\s;&|(])(make|go|sh|bash|eval|source|exec|xargs|env|ln|cp|mv|rm|chmod|tar|unzip|python3?|perl|awk\s+-f)\s`)
	var out []string
	for i := f.start; i <= f.end; i++ {
		line := j.lines[i]
		if isComment(line) {
			continue
		}
		if forbidden.MatchString(line) {
			out = append(out, fmt.Sprintf("judge.sh:%d: protected_intact reads a run's tree and may only read it: %s", i+1, strings.TrimSpace(line)))
		}
		if strings.Contains(line, "g ") && strings.Contains(line, "$path") && !strings.Contains(line, "hash-object") {
			out = append(out, fmt.Sprintf("judge.sh:%d: protected_intact may run only g hash-object on a run's file: %s", i+1, strings.TrimSpace(line)))
		}
	}
	return out
}

// environmentFindings: every go command of the judge has the fixed environment, whatever the caller had.
func (j judgeText) environmentFindings() []string {
	var out []string
	text := strings.Join(j.lines, "\n")
	if !strings.Contains(text, "GOVCS='*:off'") {
		out = append(out, "judge.sh does not export GOVCS='*:off' before its first go command")
	}
	f, ok := j.funcs["clean_run"]
	if !ok {
		return append(out, "judge.sh has no clean_run")
	}
	body := strings.Join(j.lines[f.start:f.end+1], "\n")
	for _, want := range []string{`"GOVCS=*:off"`, `"GOENV=off"`, `"GOTOOLCHAIN=local"`, `"GIT_ALLOW_PROTOCOL=`, `"GOWORK=off"`, "env -i"} {
		if !strings.Contains(body, want) {
			out = append(out, "clean_run does not set "+want+" for every go command")
		}
	}
	return out
}

func judgeRuleFindings(text string) []string {
	j := parseJudge(text)
	var out []string
	out = append(out, j.gitFindings()...)
	out = append(out, j.afterRunFindings()...)
	out = append(out, j.readerFindings()...)
	out = append(out, j.environmentFindings()...)
	return out
}

func TestJudgeAfterARunTouchesNothingARunCouldHaveWritten(t *testing.T) {
	if f := judgeRuleFindings(repoFile(t, "scripts/ci/judge.sh")); len(f) != 0 {
		t.Fatal(strings.Join(f, "\n"))
	}
}

// Each mutation puts back one way the rule was once broken; the rule must refuse every one.
func TestJudgeAfterARunRuleRefusesEachWayToBreakIt(t *testing.T) {
	text := repoFile(t, "scripts/ci/judge.sh")
	after := "# ==== " + judgeMarker + ": from here on everything a run wrote is hostile (docs/gates.md, \"After a run\") ====\n"
	if !strings.Contains(text, after) {
		t.Fatal("the marker line has changed: update this test")
	}
	mutations := map[string][2]string{
		"git run by name":                        {`g hash-object --no-filters -- "$path"`, `git hash-object --no-filters -- "$path"`},
		"git in a run's directory":               {after, after + "gn -C \"$run/verdict\" status\n"},
		"the post-run module download":           {after, after + "modules_ok \"$run/verdict\" \"$rungomod\"\n"},
		"an unsandboxed go command on a run":     {after, after + "(cd \"$run/verdict\" && clean_run no \"$state/gocache\" \"$gomodcache\" \"$state/home\" \"$state/tmp\" go mod download)\n"},
		"a script of the run":                    {after, after + "sh \"$run/verdict/build.sh\"\n"},
		"the user's repository":                  {after, after + "g --git-dir=\"$gitdir\" log\n"},
		"the trusted step again":                 {after, after + "trusted_step\n"},
		"a bare go command":                      {after, after + "go env GOROOT\n"},
		"no GOVCS in clean_run":                  {`"GOVCS=*:off" `, ``},
		"no protocol limit in clean_run":         {`"GIT_ALLOW_PROTOCOL=$cr_protocols" `, ``},
		"a copy in the reader":                   {"\t\tcd \"$pi_tree\"\n", "\t\tcd \"$pi_tree\"\n\t\tcp -a x y\n"},
		"a file sourced after a run":             {after, after + ". \"$run/verdict/env.sh\"\n"},
		"no marker, so no rule":                  {after, "\n"},
		"a run's directory handed to a command":  {after, after + "tar -C \"$run/verdict\" -cf x .\n"},
		"a script of the run inside fresh_run":   {"\tmkdir -p \"$run/tmp\" \"$run/home\"\n", "\tmkdir -p \"$run/tmp\" \"$run/home\"\n\tsh \"$run/verdict/x\"\n"},
		"the run's directory under another name": {after, after + "d=$run\nsh \"$d/x\"\n"},
		"a loop over a run's directory":          {after, after + "for d in \"$run/verdict\"; do :; done\n"},
		"make in a run's tree after a prepare":   {after, after + "prepare \"$run/own\" x; make -C \"$run/own\" check\n"},
		"a file sourced from the pipeline":       {"pg_url=\"$pg_service_url\"\n", ". \"$root/scripts/ci/go-env.sh\"\n"},
	}
	for name, m := range mutations {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(text, m[0]) {
				t.Fatalf("the text to mutate is not in judge.sh: %q", m[0])
			}
			if f := judgeRuleFindings(strings.Replace(text, m[0], m[1], 1)); len(f) == 0 {
				t.Fatal("the rule accepted a script that breaks it")
			}
		})
	}
}
