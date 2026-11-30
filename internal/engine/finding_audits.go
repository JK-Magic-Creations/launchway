package engine

import (
	"strings"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// isUnreadAudit says a step runs a dependency audit (npm, pnpm or yarn audit, pip-audit, or the starter library's audit
// scripts) as a command of its own, and does not hand its findings to Launchway in a report it reads. The output of
// these audits (npm's JSON, pip-audit's text) is not a report this release reads, so what such a step finds is in no
// total: the Security tab says so. A word in a step's name, in a comment or in text it prints does not make a step an
// audit.
func isUnreadAudit(s *pipeline.Step) bool {
	if s == nil || (s.Reports != nil && len(s.Reports.Findings) > 0) {
		return false
	}
	for _, line := range strings.Split(s.Run, "\n") {
		if i := strings.Index(line, "#"); i >= 0 && strings.TrimSpace(line[:i]) == "" {
			continue // a comment line
		}
		for _, cmd := range strings.FieldsFunc(line, func(r rune) bool { return r == ';' || r == '&' || r == '|' || r == '(' || r == ')' }) {
			if isAuditCommand(strings.Fields(cmd)) {
				return true
			}
		}
	}
	return false
}

func isAuditCommand(f []string) bool {
	for len(f) > 0 && strings.Contains(f[0], "=") && !strings.HasPrefix(f[0], "/") && !strings.HasPrefix(f[0], "$") {
		f = f[1:] // VAR=value before the command
	}
	if len(f) == 0 {
		return false
	}
	switch base := f[0][strings.LastIndex(f[0], "/")+1:]; {
	case base == "pip-audit":
		return true
	case base == "audit.sh":
		return strings.Contains(f[0], "scripts/node/") || strings.Contains(f[0], "scripts/python/")
	case base == "npm" || base == "pnpm" || base == "yarn":
		for _, a := range f[1:min(len(f), 3)] {
			if a == "audit" {
				return true
			}
		}
	case strings.HasPrefix(base, "python") && len(f) >= 3 && f[1] == "-m" && f[2] == "pip_audit":
		return true
	}
	return false
}

// unreadAudits names the steps of a run that ran a dependency audit whose output is not read.
func unreadAudits(st *RunState) []string {
	var out []string
	for _, s := range st.Pipeline.Steps {
		if ss := st.Steps[s.ID]; ss != nil && (ss.Status == StepSucceeded || ss.Status == StepFailed) && isUnreadAudit(s) {
			out = append(out, s.ID)
		}
	}
	return out
}
