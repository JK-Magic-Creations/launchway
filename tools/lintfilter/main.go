// Command lintfilter reads the JSON report of golangci-lint and prints the findings the gate holds the code to:
// every finding, except the duplicate-code finding (dupl) on a file that is on the generated-files list of the rules
// file, matched by exact path. Usage: lintfilter RULES_FILE REPORT PREFIX
// PREFIX is the directory the report's absolute paths start with; it is cut off so that paths are relative to it.
// The exit status is 0 when nothing is left, 1 when a finding is printed, and 2 on a usage or read error.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/covercheck/check"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := judge(args, out, errOut)
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

type issue struct {
	FromLinter string
	Text       string
	Pos        struct {
		Filename string
		Line     int
		Column   int
	}
}

func judge(args []string, out, errOut *sink.Sink) int {
	if len(args) != 3 {
		errOut.Println("usage: lintfilter RULES_FILE REPORT PREFIX")
		return 2
	}
	generated, issues, err := read(args[0], args[1])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	if len(generated) == 0 {
		errOut.Println("lint:", args[0], "holds no generated-files list")
		return 2
	}
	prefix := strings.TrimSuffix(args[2], "/") + "/"
	kept := 0
	for _, is := range issues {
		file := strings.TrimPrefix(is.Pos.Filename, prefix)
		if is.FromLinter == "dupl" && slices.Contains(generated, file) {
			continue
		}
		out.Printf("%s:%d:%d: %s (%s)\n", file, is.Pos.Line, is.Pos.Column, is.Text, is.FromLinter)
		kept++
	}
	if kept > 0 {
		return 1
	}
	return 0
}

func read(rulesPath, reportPath string) ([]string, []issue, error) {
	rules, err := os.Open(filepath.Clean(rulesPath))
	if err != nil {
		return nil, nil, fmt.Errorf("read the rules file: %w", err)
	}
	defer func() { _ = rules.Close() }()
	generated, err := check.GeneratedFromRules(rules)
	if err != nil {
		return nil, nil, err
	}
	raw, err := os.ReadFile(filepath.Clean(reportPath))
	if err != nil {
		return nil, nil, fmt.Errorf("read the lint report: %w", err)
	}
	var report struct{ Issues []issue }
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, nil, fmt.Errorf("read the lint report: %w", err)
	}
	return generated, report.Issues, nil
}
