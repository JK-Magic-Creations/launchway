package change

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/expression"
)

// Env is the context a risk rule or a standard-change template is written in: the change, the service it is for (the
// Repository and its history here), the component, the Environment, the Flight and the variables. CEL decides, so a rule's
// condition is CEL; a message that has a value in it would be expr (the same two languages as everywhere else).
var Env = expression.NewEnv("change", "service", "component", "environment", "run", "vars")

// The risk levels.
const (
	LevelLow    = "low"
	LevelMedium = "medium"
	LevelHigh   = "high"
)

// Default thresholds: below 30 is low, 30 to 59 medium, 60 and over high (a start; an Organization edits them).
const (
	DefaultMediumAt = 30
	DefaultHighAt   = 60
)

// Rule is one risk rule: a weight added to the score when its CEL condition is true.
type Rule struct {
	Name   string `json:"name"`
	Weight int    `json:"weight"`
	When   string `json:"when"`
}

// Group is who may give a Clearance, and how many distinct people must.
type Group struct {
	Users  []string `json:"users,omitempty"`
	Groups []string `json:"groups,omitempty"`
	Count  int      `json:"count,omitempty"` // distinct people needed; 1 when not written
}

// Restricts says whether the group names anybody.
func (g *Group) Restricts() bool { return g != nil && (len(g.Users) > 0 || len(g.Groups) > 0) }

// Allows says whether a person, with the groups their sign-in gave them, is in the group; anybody is when it names none.
func (g *Group) Allows(user string, groups []string) bool {
	if !g.Restricts() {
		return true
	}
	for _, u := range g.Users {
		if strings.EqualFold(u, user) {
			return true
		}
	}
	for _, have := range groups {
		for _, want := range g.Groups {
			if have == want {
				return true
			}
		}
	}
	return false
}

// Needed is how many distinct people must approve.
func (g *Group) Needed() int {
	if g == nil || g.Count < 1 {
		return 1
	}
	return g.Count
}

// Describe says who may decide, for a message.
func (g *Group) Describe() string {
	if !g.Restricts() {
		return "anyone who may launch to the Environment, other than the person who made the change"
	}
	var parts []string
	if len(g.Groups) > 0 {
		parts = append(parts, "members of the group "+strings.Join(g.Groups, " or "))
	}
	if len(g.Users) > 0 {
		parts = append(parts, "the user "+strings.Join(g.Users, " or "))
	}
	return strings.Join(parts, ", or ")
}

// Policy is the Organization's change policy: the risk rules and thresholds, who gives a Clearance and who sits on the
// board (the CAB), and the two switches the small default leaves off.
type Policy struct {
	Rules    []Rule `json:"rules"`
	MediumAt int    `json:"medium_at"`
	HighAt   int    `json:"high_at"`
	// Approvers may give the Clearance a normal change of medium risk needs; empty means anyone who may launch there.
	Approvers *Group `json:"approvers,omitempty"`
	// CAB gives the Clearance a high-risk change needs, as a quorum (Count). With no CAB named a high-risk change needs a
	// normal Clearance, with a stronger warning.
	CAB *Group `json:"cab,omitempty"`
	// AllowSelf lets the person who made a change clear it. Unset: on in an Organization with one person, off once there
	// are two. A Project in card-data scope never lets it, whatever this says.
	AllowSelf *bool `json:"allow_self,omitempty"`
	// ReviewWithinHours is how long an emergency change may go without its review before it is shown as overdue (72).
	ReviewWithinHours int `json:"review_within_hours,omitempty"`
	// Templates says where the standard changes are read from: a library of the server, pinned to a tag or a full commit
	// id, and a directory of YAML files in it. Changing them is a reviewed commit and a new tag.
	Templates *TemplateSource `json:"templates,omitempty"`
	// AutoConfirmIncidents lets a strong incident-to-change link confirm itself instead of waiting for a person.
	AutoConfirmIncidents bool `json:"auto_confirm_incidents,omitempty"`
}

// DefaultRules are the rules a Policy has until an Organization changes them.
func DefaultRules() []Rule {
	return []Rule{
		{Name: "Large change", Weight: 20, When: `change.files_changed > 200`},
		{Name: "Touches migrations or infrastructure", Weight: 25, When: `change.paths.exists(p, begins(p, "migrations/") || begins(p, "infra/") || begins(p, "terraform/"))`},
		{Name: "Commits not read", Weight: 30, When: `!change.known_range`},
		{Name: "Tests failed or missing", Weight: 40, When: `change.tests != "passed"`},
		{Name: "High or critical findings", Weight: 30, When: `change.findings.high + change.findings.critical > 0`},
		// A scan that did no work is not a clean scan: what it would have found is unknown. Weighed like the findings it
		// hides (30), so that a change that is otherwise quiet reaches the medium threshold and needs a Clearance.
		{Name: "Security scans could not run", Weight: 30, When: `size(change.scans_could_not_run) > 0`},
		{Name: "Service has failed often", Weight: 20, When: `service.change_fail_rate_90d > 0.15`},
		{Name: "Outside business hours", Weight: 10, When: `change.outside_business_hours`},
		{Name: "Destroys resources", Weight: 35, When: `change.plan.destroy > 0`},
		{Name: "Changes a database", Weight: 25, When: `change.kinds.exists(k, k == "database")`},
	}
}

// DefaultPolicy is the policy of an Organization that has set nothing.
func DefaultPolicy() Policy {
	return Policy{Rules: DefaultRules(), MediumAt: DefaultMediumAt, HighAt: DefaultHighAt, ReviewWithinHours: 72}
}

// WithDefaults fills in what a stored policy left out.
func (p Policy) WithDefaults() Policy {
	if p.Rules == nil {
		p.Rules = DefaultRules()
	}
	if p.MediumAt == 0 {
		p.MediumAt = DefaultMediumAt
	}
	if p.HighAt == 0 {
		p.HighAt = DefaultHighAt
	}
	if p.ReviewWithinHours == 0 {
		p.ReviewWithinHours = 72
	}
	return p
}

// MaxRules bounds the rules of a policy.
const MaxRules = 50

// Check says what is wrong with the policy, in words: a rule that does not compile (and the language it should be in),
// a weight outside 0 to 100, thresholds out of order.
func (p Policy) Check() error {
	p = p.WithDefaults()
	if len(p.Rules) > MaxRules {
		return fmt.Errorf("a policy has at most %d rules", MaxRules)
	}
	seen := map[string]bool{}
	for i, r := range p.Rules {
		name := strings.TrimSpace(r.Name)
		switch {
		case name == "":
			return fmt.Errorf("rule %d needs a name", i+1)
		case seen[name]:
			return fmt.Errorf("the rule %q is listed twice", name)
		case r.Weight < 0 || r.Weight > 100:
			return fmt.Errorf("rule %q: a weight is between 0 and 100", name)
		}
		seen[name] = true
		if err := expression.Check(Env, expression.Decides, fmt.Sprintf("the condition of the rule %q", name), r.When); err != nil {
			return err
		}
	}
	if p.MediumAt < 1 || p.HighAt <= p.MediumAt || p.HighAt > 100 {
		return fmt.Errorf("the thresholds must satisfy 0 < medium_at < high_at <= 100 (they are %d and %d)", p.MediumAt, p.HighAt)
	}
	if p.ReviewWithinHours < 1 || p.ReviewWithinHours > 24*90 {
		return fmt.Errorf("review_within_hours is between 1 and %d", 24*90)
	}
	if t := p.Templates; t != nil && (t.Library == "" || t.Version == "") {
		return fmt.Errorf("templates needs a library and a version (a tag or a full commit id)")
	}
	for what, g := range map[string]*Group{"approvers": p.Approvers, "cab": p.CAB} {
		if g != nil && (g.Count < 0 || g.Count > 9) {
			return fmt.Errorf("%s: count is between 1 and 9", what)
		}
	}
	return nil
}

// Reason is a rule that fired, with what it added.
type Reason struct {
	Rule   string `json:"rule"`
	Weight int    `json:"weight"`
	Why    string `json:"why,omitempty"`
}

// Score is a change's risk: the total (at most 100), its level and every rule that fired.
type Score struct {
	Total   int      `json:"total"`
	Level   string   `json:"level"`
	Reasons []Reason `json:"reasons"`
}

// Level says which level a total is.
func (p Policy) Level(total int) string {
	p = p.WithDefaults()
	switch {
	case total >= p.HighAt:
		return LevelHigh
	case total >= p.MediumAt:
		return LevelMedium
	}
	return LevelLow
}

// Score evaluates every rule over the context. A rule that cannot be judged (it fails when it runs) counts as fired, with
// its weight and the reason it could not be judged: a risk that cannot be read is not a risk of nothing.
func (p Policy) Score(ctx context.Context, vars map[string]any) Score {
	p = p.WithDefaults()
	out := Score{Reasons: []Reason{}}
	for _, r := range p.Rules {
		d, err := expression.CompileDecision(Env, r.When)
		var hit bool
		why := ""
		if err == nil {
			hit, err = d.Evaluate(ctx, vars)
		}
		switch {
		case err != nil:
			hit, why = true, "could not be judged: "+err.Error()
		case hit:
			why = r.When
		}
		if hit {
			out.Total += r.Weight
			out.Reasons = append(out.Reasons, Reason{Rule: r.Name, Weight: r.Weight, Why: why})
		}
	}
	if out.Total > 100 {
		out.Total = 100
	}
	out.Level = p.Level(out.Total)
	return out
}

// TemplateSource is where the standard changes are kept in Git.
type TemplateSource struct {
	Library string `json:"library"`
	Version string `json:"version"`
	Path    string `json:"path,omitempty"` // default change-templates
}

// DefaultTemplatePath is the directory of standard changes in a library when the source names none.
const DefaultTemplatePath = "change-templates"

// Template is a standard change: a pre-approved kind of change, written as a CEL condition over the change facts and, if it
// is to apply to some components only, the Repositories it names. Templates are kept in Git and read from there.
type Template struct {
	Name         string   `json:"name"`
	When         string   `json:"when"`
	Repositories []string `json:"repositories,omitempty"` // patterns; empty means any
	Description  string   `json:"description,omitempty"`
}

// Check says what is wrong with the template.
func (t Template) Check() error {
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("a standard change needs a name")
	}
	return expression.Check(Env, expression.Decides, fmt.Sprintf("the condition of the standard change %q", t.Name), t.When)
}

// Match returns the first template (by name) whose repositories include the Repository and whose condition is true. A
// template that cannot be judged does not match: a standard change proceeds without a Clearance, so an error is a no.
func Match(ctx context.Context, templates []Template, repository string, vars map[string]any) (string, bool) {
	sorted := append([]Template(nil), templates...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, t := range sorted {
		if len(t.Repositories) > 0 && !matchesAny(t.Repositories, repository) {
			continue
		}
		d, err := expression.CompileDecision(Env, t.When)
		if err != nil {
			continue
		}
		if ok, err := d.Evaluate(ctx, vars); err == nil && ok {
			return t.Name, true
		}
	}
	return "", false
}

func matchesAny(patterns []string, s string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, s); ok {
			return true
		}
	}
	return false
}

// Vars turns a typed context into the plain values an expression reads (numbers as float64, lists as []any): the same
// shape whichever way the context was made. It is how the engine and the tests build it.
func Vars(c Context) map[string]any {
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if ch, ok := m["change"].(map[string]any); ok && ch["scans_could_not_run"] == nil {
		ch["scans_could_not_run"] = []any{} // a list a rule can take the size of, even when nothing was recorded
	}
	return m
}

// Context is the typed context of a rule: what a change is, what the service's history is, and where it goes.
type Context struct {
	Change      ChangeFacts    `json:"change"`
	Service     ServiceFacts   `json:"service"`
	Component   map[string]any `json:"component"`
	Environment EnvFacts       `json:"environment"`
	Run         RunFacts       `json:"run"`
	Vars        map[string]any `json:"vars"`
}

// ChangeFacts are what a change is.
type ChangeFacts struct {
	Type                 string   `json:"type"`
	Version              string   `json:"version"`
	PreviousVersion      string   `json:"previous_version"`
	FilesChanged         int      `json:"files_changed"`
	Paths                []string `json:"paths"`
	Tests                string   `json:"tests"` // passed, failed or none
	TestsFailed          int      `json:"tests_failed"`
	Findings             Findings `json:"findings"`
	OutsideBusinessHours bool     `json:"outside_business_hours"`
	Plan                 Plan     `json:"plan"`
	Kinds                []string `json:"kinds"`
	Starter              string   `json:"starter"`
	Authors              []string `json:"authors"`
	KnownRange           bool     `json:"known_range"`
	// ScansCouldNotRun names the security scans that did no work (the tool was missing, crashed or could not reach its
	// data): what they would have found is not known, which is not the same as nothing.
	ScansCouldNotRun []string `json:"scans_could_not_run"`
}

// Findings are the findings the change's steps reported, by severity.
type Findings struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
}

// Plan is what an infrastructure plan says it will do.
type Plan struct {
	Destroy int `json:"destroy"`
}

// ServiceFacts are the history of the Repository launching here.
type ServiceFacts struct {
	Repository        string  `json:"repository"`
	Project           string  `json:"project"`
	PCIScope          bool    `json:"pci_scope"`
	ChangeFailRate90d float64 `json:"change_fail_rate_90d"`
	CleanLaunches     int     `json:"clean_launches"`
}

// EnvFacts are where it goes.
type EnvFacts struct {
	Name      string `json:"name"`
	Tier      string `json:"tier"`
	Protected bool   `json:"protected"`
}

// RunFacts are the Flight the change comes from.
type RunFacts struct {
	Number int    `json:"number"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
}
