package inspect

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Events and a description of pods, built from the tree the runner has
// just read: nothing outside the release's tree is looked at.

// PodEvent is an event about a pod of the delivery.
type PodEvent struct {
	Pod     string `json:"pod"`
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Count   int    `json:"count"`
	Last    int64  `json:"last"`
}

// MaxEvents bounds an events answer.
const MaxEvents = 500

// EventsParams are an events request's parameters: which pods, as for logs.
type EventsParams struct {
	Pod        string `json:"pod,omitempty"`
	ReplicaSet string `json:"replica_set,omitempty"`
	Role       string `json:"role,omitempty"`
	Job        string `json:"job,omitempty"`
	// Warnings keeps only warnings.
	Warnings bool `json:"warnings,omitempty"`
}

// DescribeParams say which pod to describe.
type DescribeParams struct {
	Pod string `json:"pod"`
}

// podsOf resolves a spec to the pods of the tree, once each.
func (t *Tree) podsOf(s LogSpec) ([]*Node, []string, error) {
	targets, notes, err := t.Targets(s)
	if err != nil {
		return nil, notes, err
	}
	seen := map[string]bool{}
	var out []*Node
	for _, tg := range targets {
		if seen[tg.Pod] {
			continue
		}
		seen[tg.Pod] = true
		for i := range t.Nodes {
			if t.Nodes[i].Kind == "Pod" && t.Nodes[i].Name == tg.Pod && t.Nodes[i].Namespace == tg.Namespace {
				out = append(out, &t.Nodes[i])
			}
		}
	}
	return out, notes, nil
}

// PodEvents returns the events of the pods a spec names, merged in time
// order (newest last), the most recent MaxEvents of them.
func (t *Tree) PodEvents(p EventsParams) ([]PodEvent, []string, error) {
	pods, notes, err := t.podsOf(LogSpec{Pod: p.Pod, ReplicaSet: p.ReplicaSet, Role: p.Role, Job: p.Job})
	if err != nil {
		return nil, notes, err
	}
	var out []PodEvent
	for _, n := range pods {
		for _, e := range n.Events {
			if p.Warnings && e.Type != "Warning" {
				continue
			}
			out = append(out, PodEvent{Pod: n.Name, Type: e.Type, Reason: e.Reason, Message: e.Message, Count: e.Count, Last: e.Last})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last < out[j].Last })
	if len(out) > MaxEvents {
		out = out[len(out)-MaxEvents:]
		notes = append(notes, fmt.Sprintf("only the latest %d events are shown", MaxEvents))
	}
	return out, notes, nil
}

// Describe writes what a person asks of "describe": the pod's status, its
// containers, its events. The manifest is added by the caller, redacted.
func (t *Tree) Describe(p DescribeParams) (string, error) {
	pods, _, err := t.podsOf(LogSpec{Pod: p.Pod})
	if err != nil {
		return "", err
	}
	if len(pods) == 0 {
		return "", ErrNotInRelease
	}
	n := pods[0]
	var b strings.Builder
	fmt.Fprintf(&b, "Name:       %s\nNamespace:  %s\nHealth:     %s\n", n.Name, n.Namespace, n.Health)
	if n.Message != "" {
		fmt.Fprintf(&b, "Message:    %s\n", n.Message)
	}
	if n.Created > 0 {
		fmt.Fprintf(&b, "Created:    %s\n", time.UnixMilli(n.Created).UTC().Format(time.RFC3339))
	}
	if n.Role != "" || n.Revision != "" {
		fmt.Fprintf(&b, "Revision:   %s %s\n", n.Revision, n.Role)
	}
	if n.NotReady != nil {
		fmt.Fprintf(&b, "Not ready:  %s\n", n.NotReady.Why)
	}
	b.WriteString("Containers:\n")
	for _, c := range n.Containers {
		kind := ""
		if c.Init {
			kind = " (init)"
		}
		fmt.Fprintf(&b, "  %s%s\n    Image:     %s\n    State:     %s", c.Name, kind, c.Image, c.State)
		if c.Reason != "" {
			fmt.Fprintf(&b, " (%s)", c.Reason)
		}
		if c.ExitCode != nil {
			fmt.Fprintf(&b, ", exit code %d", *c.ExitCode)
		}
		fmt.Fprintf(&b, "\n    Ready:     %t\n    Restarts:  %d\n", c.Ready, c.Restarts)
	}
	b.WriteString("Events:\n")
	if len(n.Events) == 0 {
		b.WriteString("  none\n")
	}
	for _, e := range n.Events {
		fmt.Fprintf(&b, "  %-8s %-24s x%d  %s\n", e.Type, e.Reason, max(e.Count, 1), e.Message)
	}
	return b.String(), nil
}

// PodNamed returns one pod of the tree by name or id: a pod outside the
// release's tree is never reached.
func (t *Tree) PodNamed(name string) (*Node, error) {
	if name == "" {
		return nil, fmt.Errorf("say which pod")
	}
	pods, _, err := t.podsOf(LogSpec{Pod: name})
	if err != nil {
		return nil, err
	}
	if len(pods) == 0 {
		return nil, ErrNotInRelease
	}
	return pods[0], nil
}
