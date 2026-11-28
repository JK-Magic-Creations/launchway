package pipeline

// Urgent says whether a step is on the release lane (docs/guide/fast-start.md): a step that deploys, rolls back or
// acts on a rollout, a step that belongs to a deployment, or a step that follows one of those or an approval
// directly. Such a step is given a Station before a build step that has waited as long, and runs under the
// higher priority class when the Station has one. A person is usually waiting for it.
func (p *Pipeline) Urgent(s *Step) bool {
	if s == nil {
		return false
	}
	if s.IsDeployKind() || s.IsApproval() || s.Deployment != "" {
		return true
	}
	for _, id := range s.Needs {
		if n := p.Step(id); n != nil && (n.IsDeployKind() || n.IsApproval()) {
			return true
		}
	}
	return false
}
