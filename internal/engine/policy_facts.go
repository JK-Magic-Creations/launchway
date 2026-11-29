package engine

// The facts a policy judges, gathered from a run (see policy.go).

import (
	"slices"
	"sort"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/policy"
)

// ---- gathering facts ----

// policyInput is what every point records about the run.
func (c *cmd) policyInput(point string) policy.Input {
	st := c.st
	t := st.Trigger
	return policy.Input{Point: point, Project: st.Project, Run: st.ID, RunNumber: st.Number, Event: t.Event, Branch: t.Branch, Tag: t.Tag,
		Starter: t.Actor, SelfApproval: c.st.selfApproval(c.e)}
}

// pipelineFacts are what the run-point rules judge.
func (c *cmd) pipelineFacts() *policy.PipelineFacts {
	p := c.st.Pipeline
	f := &policy.PipelineFacts{Libraries: []policy.LibraryFact{}, Templates: []policy.TemplateFact{}, Images: []policy.ImageRef{},
		Timeouts: []policy.TimeoutFact{}, Secrets: []policy.SecretFact{}, SecretsAllowed: c.st.secretsAllowed()}
	for _, l := range p.Libraries {
		f.Libraries = append(f.Libraries, policy.LibraryFact{Name: l.Name, Repo: l.Repo, Version: l.Version, Override: l.Override, RefKind: l.RefKind, Commit: l.Commit})
	}
	for _, g := range p.Groups {
		tf := policy.TemplateFact{Group: g.ID, Library: g.Library, Template: g.Template}
		if l := p.Library(g.Library); l != nil {
			tf.Library, tf.Version, tf.RefKind = l.Repo, l.Wanted(), l.RefKind
		}
		f.Templates = append(f.Templates, tf)
	}
	for _, ct := range p.Containers {
		f.Images = append(f.Images, policy.ImageRef{Where: "container " + ct.Name, Image: ct.Image})
	}
	for _, s := range p.Steps {
		if s.Container == "" && !s.WaitsForPerson() && !s.IsDeployKind() && !s.IsImage() && !s.IsUse() && s.Image != "" {
			f.Images = append(f.Images, policy.ImageRef{Where: "step " + s.ID, Image: s.Image})
		}
		if !s.WaitsForPerson() {
			f.Timeouts = append(f.Timeouts, policy.TimeoutFact{Step: s.ID, Kind: s.Kind, Timeout: s.Timeout.D().Milliseconds()})
		}
		var names []string
		for k := range s.Secrets {
			names = append(names, k)
		}
		if s.ImageBuild != nil && s.ImageBuild.Sign != nil && s.ImageBuild.Sign.Key != nil {
			names = append(names, "(signing key "+s.ImageBuild.Sign.Key.String()+")")
		}
		if len(names) > 0 {
			sort.Strings(names)
			f.Secrets = append(f.Secrets, policy.SecretFact{Step: s.ID, Names: names})
		}
	}
	return f
}

// reusedState is the state of a run a step was reused from, read in the
// command's transaction (once per command).
func (c *cmd) reusedState(runID string) (*RunState, error) {
	if c.reused == nil {
		c.reused = map[string]*RunState{}
	}
	if st, ok := c.reused[runID]; ok {
		return st, nil
	}
	evs, _, err := loadEvents(c.tx, runID)
	if err != nil {
		return nil, err
	}
	st := c.e.fold(evs)
	c.reused[runID] = st
	return st, nil
}

func countsOf(c FindingCounts) policy.Counts {
	return policy.Counts{Total: c.Total, Critical: c.Critical, High: c.High, Medium: c.Medium, Low: c.Low, Unknown: c.Unknown}
}

// imageFacts are what an image step will do, as its job says.
func imageFacts(def *pipeline.Step, j *ImageJob) *policy.ImageStep {
	f := &policy.ImageStep{Push: j.Push, Registries: []string{}, SBOM: j.SBOM, Provenance: j.Provenance}
	for _, t := range j.Tags {
		if !slices.Contains(f.Registries, t.Registry) {
			f.Registries = append(f.Registries, t.Registry)
		}
	}
	if j.Cache != nil && j.Push {
		f.Cache = j.Cache.Registry
	}
	if j.Scan != nil {
		f.ScanMode, f.ScanFailOn = nonEmpty(j.Scan.Mode, "report"), j.Scan.FailOn
	}
	if s := def.ImageBuild.Sign; s != nil {
		f.Sign = "runner"
		if s.Key != nil {
			f.Sign = "key"
		}
	}
	return f
}
