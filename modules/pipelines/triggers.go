package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// JobPush is the job of a push: the module subscribes it to the Git module's signal of a moved ref (SignalRefUpdated).
const JobPush = "pipelines.on-push"

// SignalRefUpdated is the signal of the Git module the module subscribes to, and refUpdated its payload (the Git module's
// RefUpdatedSignal, read by name so the two modules do not import each other).
const SignalRefUpdated = "git.ref_updated"

type refUpdated struct {
	Repository   uuid.UUID `json:"repository"`
	Ref          string    `json:"ref"`
	Old          string    `json:"old"`
	New          string    `json:"new"`
	Changed      []string  `json:"changed"`
	ChangedKnown bool      `json:"changed_known"`
}

// PushTrigger is what a push told the Flight it started: the id of the push's event, the commit the ref moved to, whether the ref is a
// branch or a tag, and the paths the push changed when they are known.
type PushTrigger struct {
	Event   uuid.UUID
	Commit  string
	RefKind string
	// Changed holds the paths of the push when ChangedKnown is set; when it is not, the server could not list them.
	Changed      []string
	ChangedKnown bool
}

// column is the value of the changed-paths column: no value when the paths are unknown.
func (t *PushTrigger) column() []string {
	if !t.ChangedKnown {
		return nil
	}
	if t.Changed == nil {
		return []string{}
	}
	return t.Changed
}

// The events that start a Flight, as a step is told of them: EventPush for a Flight a push started, EventManual for one a person, a
// service, an agent or the system asked for.
const (
	EventPush   = "push"
	EventManual = "manual"
)

// eventOf is what started a Flight.
func eventOf(fl pipelinesdb.PipelinesFlight) string {
	if fl.TriggerEvent != nil {
		return EventPush
	}
	return EventManual
}

// refKindOf is what a Flight's ref is, when it is known: a push says at the start whether it moved a branch or a tag, a full commit id
// is a commit, and any other ref is what the Station reported when it read the definition (empty before that).
func refKindOf(fl pipelinesdb.PipelinesFlight) string {
	switch {
	case fl.TriggerRefKind != nil:
		return *fl.TriggerRefKind
	case fullCommit(fl.Ref):
		return RefCommit
	}
	return deref(fl.RefKind)
}

// The decisions a trigger records.
const (
	DecisionStarted = "started"
	DecisionSkipped = "skipped"
	// CauseNotTriggered is the cause of a Flight a push started and the definition's on.push did not want.
	CauseNotTriggered = "not_triggered"
)

// KindTriggerDecided is the entry of a push's decision for one pipeline: started, or skipped with the reason.
const KindTriggerDecided entry.Kind = "pipelines.trigger_decided"

func triggerKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindTriggerDecided, Explain: "A push was weighed for a pipeline: it started a Flight, or it did not, with the reason in words.",
		Fields: []entry.Field{
			{Name: "pipeline", Type: entry.FieldUUID}, {Name: "flight", Type: entry.FieldUUID}, {Name: "ref", Type: entry.FieldString, Max: refBound},
			{Name: "decision", Type: entry.FieldString, Max: 16}, {Name: "reason", Type: entry.FieldString, Max: 200},
		},
	}}
}

// maxLinked is the most pipelines of one repository a push is weighed for: the most an Organization may hold.
const maxLinked = 10001

// OnPush is the job of a ref a push moved. For every live pipeline linked to the repository it starts a Flight at the pushed commit,
// once for each pipeline however often the event is delivered; the Flight's definition is read at that commit and its on.push decides,
// when it is read, whether the push wanted it (see decidePush). A ref that is neither a branch nor a tag, one the push deleted, and a
// pipeline that cannot start a Flight now (no pool, too many open Flights) start nothing, and the last two leave an entry that says why.
func (f *Flights) OnPush(ctx context.Context, u *work.Unit, raw []byte) error {
	var body module.SignalBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("the payload of a push: %w", err)
	}
	if body.Version != 1 || body.Signal != SignalRefUpdated {
		return fmt.Errorf("the payload of a push is version %d of %q, not one this module reads", body.Version, body.Signal)
	}
	var ev refUpdated
	if err := json.Unmarshal(body.Payload, &ev); err != nil {
		return fmt.Errorf("the push: %w", err)
	}
	kind, name, ok := refOf(ev.Ref)
	if !ok || zeroID(ev.New) || ev.Repository == uuid.Nil {
		return nil
	}
	rows, err := pipelinesdb.New(u.Tx()).LivePipelinesOfRepository(ctx, pipelinesdb.LivePipelinesOfRepositoryParams{
		OrgID: u.Organization(), RepositoryID: &ev.Repository, Most: maxLinked,
	})
	if err != nil {
		return err
	}
	trigger := PushTrigger{Event: body.ID, Commit: ev.New, RefKind: kind, Changed: ev.Changed, ChangedKnown: ev.ChangedKnown}
	for _, row := range rows {
		if err = f.startPush(ctx, u, row, name, trigger); err != nil {
			return err
		}
	}
	return nil
}

// startPush starts the Flight of one pipeline for a push, or records why it did not.
func (f *Flights) startPush(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, name string, t PushTrigger) error {
	db := pipelinesdb.New(u.Tx())
	if _, err := db.TriggeredFlight(ctx, pipelinesdb.TriggeredFlightParams{OrgID: u.Organization(), PipelineID: row.ID, TriggerEvent: &t.Event}); err == nil {
		return nil // the event was delivered before: its Flight exists
	} else if !tenancy.IsNoRows(err) {
		return err
	}
	skip := func(reason string) error { return skipped(ctx, u, row.ID, name, reason) }
	if f.units == nil {
		return ErrNoQueue
	}
	pool := poolOf(row.PoolID)
	switch {
	case pool == uuid.Nil:
		return skip("the pipeline names no pool of Stations")
	case validRef(name) != nil:
		return skip("the name of the ref is not one a Flight runs at")
	}
	locked, err := db.LockLiveShared(ctx, pipelinesdb.LockLiveSharedParams{OrgID: u.Organization(), ID: row.ID})
	if tenancy.IsNoRows(err) || err == nil && locked.IsArchived {
		return nil // it was archived or trashed since the push was queued
	}
	if err != nil {
		return err
	}
	hours, number, err := f.admit(ctx, u, row.ID)
	if errors.Is(err, ErrFlightLimit) {
		return skip("the pipeline holds its limit of Flights that have not ended")
	}
	if err != nil {
		return err
	}
	_, err = f.begin(ctx, u, locked, pool, name, number, hours, &t)
	return err
}

func skipped(ctx context.Context, u *work.Unit, pipeline uuid.UUID, ref, reason string) error {
	return u.Record(ctx, entry.Entry{Kind: KindTriggerDecided, Target: entry.Ref{Kind: TargetPipeline, ID: pipeline}, Facts: map[string]any{
		"pipeline": pipeline, "ref": truncate(ref, refBound), "decision": DecisionSkipped, "reason": reason,
	}})
}

// refOf names what a full ref is: a branch or a tag and its short name, or false for any other ref.
func refOf(ref string) (kind, name string, ok bool) {
	if n, found := strings.CutPrefix(ref, "refs/heads/"); found && n != "" {
		return RefBranch, n, true
	}
	if n, found := strings.CutPrefix(ref, "refs/tags/"); found && n != "" {
		return RefTag, n, true
	}
	return "", "", false
}

func zeroID(id string) bool { return id != "" && strings.Trim(id, "0") == "" }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// decidePush says whether the on.push of a definition wants a push, and why in words. A push of a branch is wanted when the file lists no
// branch and no tag (any branch), or lists a pattern the branch matches; a push of a tag, when a listed tag pattern matches it. On a branch
// the paths narrow it: with paths, one changed path must match one of them; with paths_ignore, not every changed path may match one of
// them. A push whose changed paths are unknown matches every paths filter, and says so. The patterns are the definition's own: * matches
// within one path segment, ? one character, [a-z] a range.
func decidePush(t *definition.PushTrigger, kind, name string, changed []string, known bool) (bool, string) {
	if t == nil {
		return false, "the definition has no on.push"
	}
	switch kind {
	case RefBranch:
		if !t.AllBranches && !anyMatch(t.Branches, name) {
			return false, fmt.Sprintf("the branch %s matches none of on.push.branches", name)
		}
	case RefTag:
		if !anyMatch(t.Tags, name) {
			return false, fmt.Sprintf("the tag %s matches none of on.push.tags", name)
		}
		return true, fmt.Sprintf("the tag %s matches on.push.tags", name)
	default:
		return false, "the push is not of a branch or a tag"
	}
	if len(t.Paths) == 0 && len(t.PathsIgnore) == 0 {
		return true, fmt.Sprintf("the branch %s matches on.push", name)
	}
	if !known {
		return true, fmt.Sprintf("the branch %s matches on.push, and the changed paths are unknown, so the paths filter is taken as matching", name)
	}
	if len(t.Paths) > 0 {
		for _, p := range changed {
			if anyMatch(t.Paths, p) {
				return true, fmt.Sprintf("the branch %s matches on.push and the path %s matches on.push.paths", name, p)
			}
		}
		return false, "no changed path matches on.push.paths"
	}
	for _, p := range changed {
		if !anyMatch(t.PathsIgnore, p) {
			return true, fmt.Sprintf("the branch %s matches on.push and the path %s is not in on.push.paths_ignore", name, p)
		}
	}
	return false, "every changed path matches on.push.paths_ignore"
}

func anyMatch(patterns []string, s string) bool {
	for _, p := range patterns {
		if ok, err := path.Match(p, s); err == nil && ok {
			return true
		}
	}
	return false
}
