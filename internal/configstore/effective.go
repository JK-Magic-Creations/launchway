package configstore

import (
	"context"
	"sort"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// Value is a setting's effective value in a place, and why.
type Value struct {
	Name        string                `json:"name"`
	Type        appconfig.Type        `json:"type"`
	Mode        appconfig.Mode        `json:"mode"`
	Description string                `json:"description,omitempty"`
	Safe        any                   `json:"safe,omitempty"`
	Set         bool                  `json:"set"`
	Value       any                   `json:"value,omitempty"`
	Why         appconfig.Explanation `json:"why"`
	// Conflict is the message of a conflict between layers, when there is one
	// (it is refused when written, so this is only for data written by hand).
	Conflict string `json:"conflict,omitempty"`
}

// Effective gives every setting of an application the value it has in a place.
func (s *Service) Effective(ctx context.Context, p Place) ([]Value, error) {
	if err := p.check(true); err != nil {
		return nil, err
	}
	defs, err := s.Settings(ctx, p)
	if err != nil {
		return nil, err
	}
	all, err := s.layerSet(p, "")
	if err != nil {
		return nil, err
	}
	byName := map[string][]appconfig.Layer{}
	for name, ls := range groupByName(all) {
		byName[name] = toLayers(ls)
	}
	out := make([]Value, 0, len(defs))
	for _, d := range defs {
		v := Value{Name: d.Name, Type: d.Type, Mode: d.Mode, Description: d.Description, Safe: d.Safe}
		ex, err := appconfig.Resolve(byName[d.Name], appconfig.Placement{Environment: p.Environment, Zone: p.Zone})
		if err != nil {
			v.Conflict = err.Error()
		}
		v.Why = ex
		if ex.Winner != nil {
			v.Set, v.Value = true, ex.Winner.Value
		}
		out = append(out, v)
	}
	return out, nil
}

// Explain says why a setting has the value it has in a place, in one rule.
func (s *Service) Explain(ctx context.Context, p Place, name string) (*Value, error) {
	vs, err := s.Effective(ctx, p)
	if err != nil {
		return nil, err
	}
	for i := range vs {
		if vs[i].Name == name {
			return &vs[i], nil
		}
	}
	return nil, errNoSetting(p, name)
}

func errNoSetting(p Place, name string) error {
	return notFound("%s has no setting %s", p.Service, name)
}

func notFound(f string, a ...any) error { return wrap(engine.ErrNotFound, f, a...) }

// Static returns the values to deliver to a runtime: the static settings that
// have a value in the place.
func (s *Service) Static(ctx context.Context, p Place) (appconfig.Values, error) {
	vs, err := s.Effective(ctx, p)
	if err != nil {
		return nil, err
	}
	out := appconfig.Values{}
	for _, v := range vs {
		if v.Mode == appconfig.Static && v.Set {
			out[v.Name] = v.Value
		}
	}
	return out, nil
}

// Comparison is the difference between two environments of an application.
type Comparison struct {
	From    string             `json:"from"`
	To      string             `json:"to"`
	Zone    string             `json:"zone,omitempty"`
	Changes []appconfig.Change `json:"changes"`
	Same    int                `json:"same"`
}

// Compare lists what differs between two environments' effective values.
func (s *Service) Compare(ctx context.Context, p Place, from, to string) (*Comparison, error) {
	if from == "" || to == "" {
		return nil, invalid("say the two environments to compare")
	}
	get := func(env string) (appconfig.Values, error) {
		q := p
		q.Environment = env
		vs, err := s.Effective(ctx, q)
		if err != nil {
			return nil, err
		}
		out := appconfig.Values{}
		for _, v := range vs {
			if v.Set {
				out[v.Name] = v.Value
			}
		}
		return out, nil
	}
	a, err := get(from)
	if err != nil {
		return nil, err
	}
	b, err := get(to)
	if err != nil {
		return nil, err
	}
	ch := appconfig.Diff(a, b)
	names := map[string]bool{}
	for _, c := range ch {
		names[c.Name] = true
	}
	same := 0
	for k := range a {
		if _, ok := b[k]; ok && !names[k] {
			same++
		}
	}
	sort.Slice(ch, func(i, j int) bool { return ch[i].Name < ch[j].Name })
	return &Comparison{From: from, To: to, Zone: p.Zone, Changes: ch, Same: same}, nil
}

// ImportInput brings values a team already has into an environment.
type ImportInput struct {
	Place
	// Format is env (an environment file) or configmap (a ConfigMap as YAML or JSON).
	Format string
	Text   string
	// Apply makes the changes; without it the import is only planned.
	Apply  bool
	Reason string
	// Live makes the settings it defines live ones.
	Live bool
}

// ImportItem is what an import did or would do with one entry.
type ImportItem struct {
	appconfig.Proposed
	// Result is planned, defined, set, waiting (for an approval), unchanged or skipped.
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

// Import reads an environment file or a ConfigMap and plans, or makes, the
// settings and values it holds. A name that looks like a secret is never
// imported: the plan lists it so a secret reference can be made for it.
func (s *Service) Import(ctx context.Context, who Actor, in ImportInput) ([]ImportItem, error) {
	if err := in.Place.check(true); err != nil {
		return nil, err
	}
	var entries []appconfig.Entry
	var err error
	switch in.Format {
	case "env", "":
		entries, err = appconfig.ParseEnvFile(in.Text)
	case "configmap":
		entries, err = appconfig.ParseConfigMap(in.Text)
	default:
		return nil, invalid("format is env or configmap")
	}
	if err != nil {
		return nil, invalid("%v", err)
	}
	if len(entries) > 500 {
		return nil, invalid("an import is at most 500 entries")
	}
	existing, err := s.Settings(ctx, in.Place)
	if err != nil {
		return nil, err
	}
	have := map[string]Setting{}
	for _, d := range existing {
		have[d.Name] = d
	}
	var out []ImportItem
	for _, p := range appconfig.PlanImport(entries) {
		it := ImportItem{Proposed: p, Result: "planned"}
		if p.Skip != "" {
			it.Result, it.Detail = "skipped", p.Skip
			out = append(out, it)
			continue
		}
		if d, ok := have[p.Setting]; ok {
			it.Type = d.Type
			if _, err := d.Value(p.Value); err != nil {
				it.Result, it.Detail = "skipped", err.Error()
			}
		}
		if !in.Apply || it.Result == "skipped" {
			out = append(out, it)
			continue
		}
		if _, ok := have[p.Setting]; !ok {
			mode := appconfig.Static
			if in.Live {
				mode = appconfig.Live
			}
			if _, err := s.Define(ctx, who, in.Place, appconfig.Def{Name: p.Setting, Type: p.Type, Mode: mode}, "imported: "+in.Reason); err != nil {
				it.Result, it.Detail = "skipped", err.Error()
				out = append(out, it)
				continue
			}
		}
		o, err := s.Set(ctx, who, SetInput{Place: in.Place, Name: p.Setting, Value: p.Value, Reason: "imported: " + in.Reason})
		switch {
		case err != nil && isSame(err):
			it.Result = "unchanged"
		case err != nil:
			it.Result, it.Detail = "skipped", err.Error()
		case o.Waiting:
			it.Result = "waiting"
		default:
			it.Result = "set"
		}
		out = append(out, it)
	}
	return out, nil
}
