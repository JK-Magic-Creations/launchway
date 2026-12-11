package check

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"gopkg.in/yaml.v3"
)

// LintConfig is the whole of .golangci.yml. The schema is closed: a key that is not here is refused, so a
// preset, an exclusion path, a baseline or a skip setting cannot be added. Every setting that matters
// is a required field with one allowed value or a floor.
type LintConfig struct {
	Version string `yaml:"version"`
	Run     struct {
		Timeout             string `yaml:"timeout"`
		Tests               bool   `yaml:"tests"`
		ModulesDownloadMode string `yaml:"modules-download-mode"`
	} `yaml:"run"`
	Linters struct {
		Default    string   `yaml:"default"`
		Enable     []string `yaml:"enable"`
		Exclusions struct {
			Generated string `yaml:"generated"`
		} `yaml:"exclusions"`
		Settings struct {
			Errcheck struct {
				CheckTypeAssertions bool `yaml:"check-type-assertions"`
				CheckBlank          bool `yaml:"check-blank"`
			} `yaml:"errcheck"`
			Govet struct {
				EnableAll bool     `yaml:"enable-all"`
				Disable   []string `yaml:"disable"`
			} `yaml:"govet"`
			Gocyclo struct {
				MinComplexity int `yaml:"min-complexity"`
			} `yaml:"gocyclo"`
			Funlen struct {
				Lines      int `yaml:"lines"`
				Statements int `yaml:"statements"`
			} `yaml:"funlen"`
			Dupl struct {
				Threshold int `yaml:"threshold"`
			} `yaml:"dupl"`
			Revive struct {
				Rules []struct {
					Name string `yaml:"name"`
				} `yaml:"rules"`
			} `yaml:"revive"`
		} `yaml:"settings"`
	} `yaml:"linters"`
	Formatters struct {
		Enable   []string `yaml:"enable"`
		Settings struct {
			Goimports struct {
				LocalPrefixes []string `yaml:"local-prefixes"`
			} `yaml:"goimports"`
		} `yaml:"settings"`
	} `yaml:"formatters"`
	Issues struct {
		MaxIssuesPerLinter int  `yaml:"max-issues-per-linter"`
		MaxSameIssues      int  `yaml:"max-same-issues"`
		UniqByLine         bool `yaml:"uniq-by-line"`
	} `yaml:"issues"`
}

// requiredLinters and requiredFormatters are the least that must be on.
func requiredLinters() []string {
	return []string{"errcheck", "errorlint", "govet", "staticcheck", "ineffassign", "unused", "gosec", "bodyclose",
		"contextcheck", "noctx", "sqlclosecheck", "rowserrcheck", "nilerr", "unconvert", "revive", "gocyclo", "funlen",
		"dupl", "misspell"}
}

func requiredFormatters() []string { return []string{"gofmt", "goimports"} }

// ParseLint reads .golangci.yml against the closed schema.
func ParseLint(text string) (LintConfig, error) {
	var cfg LintConfig
	dec := yaml.NewDecoder(bytes.NewReader([]byte(text)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("does not fit the closed schema (unknown keys are refused): %w", err)
	}
	return cfg, nil
}

// LintFindings judges one .golangci.yml on its own: it must fit the closed schema and state every linter
// and setting, with generated files linted, tests linted and nothing that hides a finding.
func LintFindings(text string) []string {
	cfg, err := ParseLint(text)
	if err != nil {
		return []string{report.Text(err)}
	}
	var out []string
	need := func(ok bool, what string) {
		if !ok {
			out = append(out, what)
		}
	}
	need(cfg.Version == "2", "version must be \"2\"")
	need(cfg.Run.Tests, "run.tests must be true: test code is linted")
	need(cfg.Run.ModulesDownloadMode == "readonly", "run.modules-download-mode must be readonly")
	need(cfg.Linters.Default == "none", "linters.default must be none, so every linter is listed")
	need(cfg.Linters.Exclusions.Generated == "disable", "linters.exclusions.generated must be disable: generated files are linted too")
	need(cfg.Linters.Settings.Errcheck.CheckTypeAssertions && cfg.Linters.Settings.Errcheck.CheckBlank, "errcheck must check type assertions and blank assignments")
	need(cfg.Linters.Settings.Govet.EnableAll, "govet must enable all analyzers")
	need(cfg.Linters.Settings.Gocyclo.MinComplexity > 0 && cfg.Linters.Settings.Funlen.Lines > 0 &&
		cfg.Linters.Settings.Funlen.Statements > 0 && cfg.Linters.Settings.Dupl.Threshold > 0, "gocyclo, funlen and dupl must state their limits")
	need(cfg.Issues.MaxIssuesPerLinter == 0 && cfg.Issues.MaxSameIssues == 0 && !cfg.Issues.UniqByLine,
		"issues must report every finding: max-issues-per-linter 0, max-same-issues 0, uniq-by-line false")
	if gone := missing(requiredLinters(), cfg.Linters.Enable); len(gone) > 0 {
		out = append(out, list("linters not enabled:", gone))
	}
	if gone := missing(requiredFormatters(), cfg.Formatters.Enable); len(gone) > 0 {
		out = append(out, list("formatters not enabled:", gone))
	}
	if len(cfg.Formatters.Settings.Goimports.LocalPrefixes) == 0 {
		out = append(out, "goimports must state local-prefixes")
	}
	return out
}

func reviveRules(cfg LintConfig) []string {
	names := make([]string, 0, len(cfg.Linters.Settings.Revive.Rules))
	for _, r := range cfg.Linters.Settings.Revive.Rules {
		names = append(names, r.Name)
	}
	return names
}

// compareLint refuses a linter or formatter turned off, a limit raised, an analyzer disabled and a
// revive rule removed. A lower limit, a new linter and a new rule are stricter and pass.
func compareLint(base, head string) []string {
	b, err := ParseLint(base)
	if err != nil {
		return []string{"the base file " + report.Text(err)}
	}
	h, err := ParseLint(head)
	if err != nil {
		return []string{report.Text(err)}
	}
	var out []string
	if gone := missing(b.Linters.Enable, h.Linters.Enable); len(gone) > 0 {
		out = append(out, list("linters disabled:", gone))
	}
	if gone := missing(b.Formatters.Enable, h.Formatters.Enable); len(gone) > 0 {
		out = append(out, list("formatters disabled:", gone))
	}
	if extra := added(b.Linters.Settings.Govet.Disable, h.Linters.Settings.Govet.Disable); len(extra) > 0 {
		out = append(out, list("govet analyzers disabled:", extra))
	}
	if gone := missing(reviveRules(b), reviveRules(h)); len(gone) > 0 {
		out = append(out, list("revive rules removed:", gone))
	}
	if gone := missing(b.Formatters.Settings.Goimports.LocalPrefixes, h.Formatters.Settings.Goimports.LocalPrefixes); len(gone) > 0 {
		out = append(out, list("goimports local prefixes removed:", gone))
	}
	limits := []struct {
		name       string
		base, head int
	}{
		{"gocyclo.min-complexity", b.Linters.Settings.Gocyclo.MinComplexity, h.Linters.Settings.Gocyclo.MinComplexity},
		{"funlen.lines", b.Linters.Settings.Funlen.Lines, h.Linters.Settings.Funlen.Lines},
		{"funlen.statements", b.Linters.Settings.Funlen.Statements, h.Linters.Settings.Funlen.Statements},
		{"dupl.threshold", b.Linters.Settings.Dupl.Threshold, h.Linters.Settings.Dupl.Threshold},
	}
	for _, l := range limits {
		if l.head > l.base {
			out = append(out, fmt.Sprintf("%s was raised from %d to %d: a higher limit lets more through", l.name, l.base, l.head))
		}
	}
	return slices.Concat(out, strictnessSwitches(b, h))
}

// strictnessSwitches reports the on/off settings that were turned to the lenient side.
func strictnessSwitches(b, h LintConfig) []string {
	var out []string
	flip := func(name string, was, is bool) {
		if was && !is {
			out = append(out, name+" was turned off")
		}
	}
	flip("run.tests", b.Run.Tests, h.Run.Tests)
	flip("errcheck.check-type-assertions", b.Linters.Settings.Errcheck.CheckTypeAssertions, h.Linters.Settings.Errcheck.CheckTypeAssertions)
	flip("errcheck.check-blank", b.Linters.Settings.Errcheck.CheckBlank, h.Linters.Settings.Errcheck.CheckBlank)
	flip("govet.enable-all", b.Linters.Settings.Govet.EnableAll, h.Linters.Settings.Govet.EnableAll)
	if b.Linters.Exclusions.Generated == "disable" && h.Linters.Exclusions.Generated != "disable" {
		out = append(out, "generated files are no longer linted: linters.exclusions.generated is "+strings.TrimSpace(h.Linters.Exclusions.Generated))
	}
	if b.Linters.Default == "none" && h.Linters.Default != "none" {
		out = append(out, "linters.default is no longer none")
	}
	return out
}
