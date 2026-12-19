package definition

import (
	"maps"
	"slices"
)

// Clone is a copy of the step that shares no slice, map or pointer with it, so that a stage that changes its copy
// leaves the definition as it was parsed.
func (s Step) Clone() Step {
	s.Needs = slices.Clone(s.Needs)
	if s.When != nil {
		when := *s.When
		s.When = &when
	}
	s.Env = maps.Clone(s.Env)
	s.Secrets = maps.Clone(s.Secrets)
	s.Artifacts = slices.Clone(s.Artifacts)
	for i := range s.Artifacts {
		s.Artifacts[i].Paths = slices.Clone(s.Artifacts[i].Paths)
	}
	s.Services = slices.Clone(s.Services)
	if s.Resources != nil {
		r := *s.Resources
		s.Resources = &r
	}
	if s.Retry != nil {
		r := *s.Retry
		r.On = slices.Clone(r.On)
		s.Retry = &r
	}
	if s.Station != nil {
		st := *s.Station
		st.Labels = slices.Clone(st.Labels)
		s.Station = &st
	}
	s.Body = cloneTree(s.Body)
	s.Cache = slices.Clone(s.Cache)
	for i := range s.Cache {
		c := &s.Cache[i]
		c.Paths = slices.Clone(c.Paths)
		c.Key.Files = slices.Clone(c.Key.Files)
		c.Key.Versions = slices.Clone(c.Key.Versions)
	}
	if s.Reports != nil {
		r := *s.Reports
		if r.Tests != nil {
			t := *r.Tests
			t.Paths = slices.Clone(t.Paths)
			r.Tests = &t
		}
		r.Findings = slices.Clone(r.Findings)
		r.SBOM = slices.Clone(r.SBOM)
		if r.Coverage != nil {
			c := *r.Coverage
			c.Paths = slices.Clone(c.Paths)
			if c.FailUnder != nil {
				f := *c.FailUnder
				c.FailUnder = &f
			}
			r.Coverage = &c
		}
		r.HTML = slices.Clone(r.HTML)
		s.Reports = &r
	}
	return s
}

// cloneTree copies a tree of maps, lists and plain values.
func cloneTree(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneTree(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = cloneValue(x[i])
		}
		return out
	}
	return v
}
