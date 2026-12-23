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
	s.Outputs = slices.Clone(s.Outputs)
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
	if s.Split != nil {
		split := *s.Split
		s.Split = &split
	}
	if s.Member != nil {
		member := *s.Member
		s.Member = &member
	}
	s.Body = cloneTree(s.Body)
	s.Cache = cloneCaches(s.Cache)
	s.Reports = s.Reports.clone()
	return s
}

func cloneCaches(in []Cache) []Cache {
	out := slices.Clone(in)
	for i := range out {
		c := &out[i]
		c.Paths = slices.Clone(c.Paths)
		c.Key.Files = slices.Clone(c.Key.Files)
		c.Key.Versions = slices.Clone(c.Key.Versions)
	}
	return out
}

func (r *Reports) clone() *Reports {
	if r == nil {
		return nil
	}
	out := *r
	if r.Tests != nil {
		t := *r.Tests
		t.Paths = slices.Clone(t.Paths)
		out.Tests = &t
	}
	out.Findings = slices.Clone(r.Findings)
	out.SBOM = slices.Clone(r.SBOM)
	if r.Coverage != nil {
		c := *r.Coverage
		c.Paths = slices.Clone(c.Paths)
		if c.FailUnder != nil {
			f := *c.FailUnder
			c.FailUnder = &f
		}
		out.Coverage = &c
	}
	out.HTML = slices.Clone(r.HTML)
	return &out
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
