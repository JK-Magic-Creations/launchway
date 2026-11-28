package configstore

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// SetInput is a change of one value.
type SetInput struct {
	Place
	// Owner is application (the default) or repository: a value shared by every
	// application of the Repository.
	Owner string
	Name  string
	Value any
	// Unset removes the value of this place instead of setting one.
	Unset  bool
	Reason string
	// Retreat says the change goes back to the declared safe value or the
	// previous one; it is refused if it does not, and it is never held for an
	// approval.
	Retreat bool
}

// Outcome is what a change did: made at once, or waiting for approvals.
type Outcome struct {
	Change  *Change `json:"change"`
	Waiting bool    `json:"waiting,omitempty"`
	Needs   string  `json:"needs,omitempty"`
}

func (s *Service) protected(env string) (bool, int) {
	if env != "" {
		e := s.d.Environment(env)
		return e.Protected, max(1, e.MinApprovals)
	}
	prot, need := false, 1
	if s.d.Environments != nil {
		for _, n := range s.d.Environments() {
			e := s.d.Environment(n)
			if e.Protected {
				prot = true
				need = max(need, e.MinApprovals)
			}
		}
	}
	return prot, need
}

func serviceOf(p Place, owner string) (string, error) {
	switch owner {
	case "", appconfig.OwnerApplication:
		return p.Service, nil
	case appconfig.OwnerRepository:
		return "", nil
	}
	return "", invalid("owner is application or repository")
}

func (s *Service) layerSet(p Place, name string) ([]store.AppConfigLayer, error) {
	return s.d.Store.Layers(s.sc(), p.Project, p.Service, name)
}

func toLayers(ls []store.AppConfigLayer) []appconfig.Layer {
	out := make([]appconfig.Layer, 0, len(ls))
	for _, l := range ls {
		var v any
		_ = json.Unmarshal([]byte(l.Value), &v)
		o := appconfig.OwnerApplication
		if l.Service == "" {
			o = appconfig.OwnerRepository
		}
		out = append(out, appconfig.Layer{Owner: o, Environment: l.Environment, Zone: l.Zone, Value: v, Version: l.Version})
	}
	return out
}

// proposeLayers returns the layers as they would be after the change.
func proposeLayers(cur []store.AppConfigLayer, key store.AppConfigLayer, unset bool) []store.AppConfigLayer {
	var out []store.AppConfigLayer
	for _, l := range cur {
		if l.Service == key.Service && l.Environment == key.Environment && l.Zone == key.Zone {
			continue
		}
		out = append(out, l)
	}
	if !unset {
		out = append(out, key)
	}
	return out
}

// lastApplied returns the most recent applied change on exactly this layer.
func (s *Service) lastApplied(project, service, env, zone, name string) (*store.AppConfigChange, error) {
	cs, err := s.d.Store.Changes(s.sc(), store.ChangeFilter{Project: project, Service: service, Environment: env, Name: name, Status: StatusApplied, Limit: 50})
	if err != nil {
		return nil, err
	}
	for i := range cs {
		if (cs[i].Action == ActionSet || cs[i].Action == ActionUnset) && cs[i].Zone == zone && cs[i].Environment == env && cs[i].Service == service {
			return &cs[i], nil
		}
	}
	return nil, nil
}

func jsonText(v any) string {
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Set changes a value. In a protected environment an advance waits for the
// approvals the environment asks for; a retreat is made at once. Either way it
// is recorded.
func (s *Service) Set(ctx context.Context, who Actor, in SetInput) (*Outcome, error) {
	if err := in.Place.check(false); err != nil {
		return nil, err
	}
	svc, err := serviceOf(in.Place, in.Owner)
	if err != nil {
		return nil, err
	}
	def, defAt, err := s.defAt(in.Place, in.Name)
	if err != nil {
		return nil, err
	}
	if len(in.Reason) > 1000 {
		return nil, invalid("a reason is at most 1000 characters")
	}
	key := store.AppConfigLayer{Project: in.Project, Service: svc, Name: in.Name, Environment: in.Environment, Zone: in.Zone, UpdatedBy: who.User, UpdatedAt: s.now()}
	if !in.Unset {
		v, err := def.Value(in.Value)
		if err != nil {
			return nil, invalid("%s: %v", in.Name, err)
		}
		key.Value = jsonText(v)
	}
	cur, err := s.layerSet(in.Place, in.Name)
	if err != nil {
		return nil, err
	}
	next := proposeLayers(cur, key, in.Unset)
	if err := appconfig.CheckLayers(toLayers(next)); err != nil {
		return nil, conflict("%v", err)
	}
	var old *store.AppConfigLayer
	for i := range cur {
		if cur[i].Service == svc && cur[i].Environment == in.Environment && cur[i].Zone == in.Zone {
			old = &cur[i]
		}
	}
	if old == nil && in.Unset {
		return nil, invalid("there is no value for %s to remove", placeText(in.Environment, in.Zone))
	}
	if old != nil && !in.Unset && appconfig.Same(jsonAny(old.Value), jsonAny(key.Value)) {
		return nil, conflict("the value of %s for %s is already that", in.Name, placeText(in.Environment, in.Zone))
	}
	retreat, err := s.isRetreat(in, def, defAt, svc, old, key)
	if err != nil {
		return nil, err
	}
	if in.Retreat && !retreat {
		return nil, invalid("that is not a retreat: a retreat goes back to the declared safe value or to the value before the last change")
	}
	prot, need := s.protected(in.Environment)
	if !retreat && strings.TrimSpace(in.Reason) == "" {
		return nil, fmt.Errorf("%w: say why", engine.ErrInvalid)
	}
	ch := store.AppConfigChange{At: s.now(), Project: in.Project, Service: svc, Environment: in.Environment, Zone: in.Zone, Name: in.Name, Action: ActionSet,
		Actor: who.User, Reason: in.Reason, Via: who.Via, Retreat: retreat, Approvals: "{}"}
	if in.Unset {
		ch.Action = ActionUnset
	}
	if old != nil {
		ch.Old = old.Value
	}
	ch.New = key.Value
	if prot && !retreat {
		ch.Status = StatusPending
		b, _ := json.Marshal(ApprovalRecord{Need: need})
		ch.Approvals = string(b)
		id, err := s.d.Store.AddChange(s.sc(), ch)
		if err != nil {
			return nil, err
		}
		ch.ID = id
		c := changeOf(ch)
		return &Outcome{Change: &c, Waiting: true, Needs: fmt.Sprintf("%d approval(s) from someone other than %s", need, who.User)}, nil
	}
	return s.apply(ctx, ch, key, in.Unset, prot, 0, who)
}

func jsonAny(s string) any {
	var v any
	_ = json.Unmarshal([]byte(s), &v)
	return v
}

// isRetreat reports whether the new value goes back: to the declared safe
// value (only if that was not changed after the current value was set, or a
// safe value could be moved to where the person wants to go and then used to
// pass for a retreat), or to the one the layer had before its last change
// (only if that change was an advance: going back from a retreat is going
// forward again), or, for an unset, to no value when the layer was only just made.
func (s *Service) isRetreat(in SetInput, def *appconfig.Def, defAt int64, svc string, old *store.AppConfigLayer, key store.AppConfigLayer) (bool, error) {
	if old == nil {
		return false, nil
	}
	if !in.Unset && def.Safe != nil && defAt <= old.UpdatedAt && appconfig.Same(def.Safe, jsonAny(key.Value)) {
		return true, nil
	}
	last, err := s.lastApplied(in.Project, svc, in.Environment, in.Zone, in.Name)
	if err != nil || last == nil || last.Retreat || last.New != old.Value {
		return false, err
	}
	if in.Unset {
		return last.Old == "", nil
	}
	return last.Old != "" && appconfig.Same(jsonAny(last.Old), jsonAny(key.Value)), nil
}

// apply writes a change that is allowed and tells the change records.
func (s *Service) apply(ctx context.Context, ch store.AppConfigChange, key store.AppConfigLayer, unset, prot bool, complete int64, who Actor) (*Outcome, error) {
	ch.Status, ch.DecidedBy, ch.DecidedAt = StatusApplied, who.User, s.now()
	if prot && s.d.Recorder != nil {
		ref, err := s.d.Recorder(ctx, ChangeInfo{Project: ch.Project, Service: ch.Service, Environment: ch.Environment, Zone: ch.Zone, Name: ch.Name,
			Action: ch.Action, Retreat: ch.Retreat, Actor: ch.Actor, Reason: ch.Reason, ChangeID: complete})
		if err != nil && !ch.Retreat {
			return nil, fmt.Errorf("the change record for this change could not be made, so the change was not: %w", err)
		}
		ch.ChangeRef = ref
	}
	w := store.Write{Change: ch, CompleteID: complete}
	if unset {
		w.DeleteLayer = &key
	} else {
		w.PutLayer = &key
	}
	id, ver, err := s.d.Store.Apply(s.sc(), w)
	if err != nil {
		return nil, mapErr(err)
	}
	ch.ID, ch.Version = id, ver
	if err := s.refreshDeliveries(ctx, ch.Project, ch.Service, ch.Environment); err != nil {
		return nil, err
	}
	c := changeOf(ch)
	return &Outcome{Change: &c}, nil
}

func (s *Service) mayDecide(ch *store.AppConfigChange, user string, groups []string) error {
	if ch.Status != StatusPending {
		return conflict("the change is %s, not waiting", ch.Status)
	}
	if user == ch.Actor && !s.d.SelfApproval() {
		return refused("you asked for this change; someone else must approve it (approvals.allow_self lets you approve your own)")
	}
	if ch.Environment != "" {
		if env := s.d.Environment(ch.Environment); env.MayApprove != nil && !env.MayApprove(user, groups) {
			return refused("only the reviewers of %s may approve changes there", ch.Environment)
		}
		return nil
	}
	// A change for every environment reaches each protected one: its reviewers must all allow it.
	if s.d.Environments != nil {
		for _, n := range s.d.Environments() {
			if env := s.d.Environment(n); env.Protected && env.MayApprove != nil && !env.MayApprove(user, groups) {
				return refused("this change reaches %s, whose reviewers you are not", n)
			}
		}
	}
	return nil
}

func (s *Service) waiting(project string, id int64) (*store.AppConfigChange, error) {
	c, err := s.d.Store.Change(s.sc(), id)
	if err != nil || c.Project != project {
		return nil, fmt.Errorf("%w: no such change", engine.ErrNotFound)
	}
	return c, nil
}

// Approve adds a person's approval to a waiting change; with enough of them
// the change is made.
func (s *Service) Approve(ctx context.Context, who Actor, project string, id int64, comment string) (*Outcome, error) {
	ch, err := s.waiting(project, id)
	if err != nil {
		return nil, err
	}
	if err := s.mayDecide(ch, who.User, who.Groups); err != nil {
		return nil, err
	}
	var rec ApprovalRecord
	_ = json.Unmarshal([]byte(ch.Approvals), &rec)
	if slices.ContainsFunc(rec.By, func(a Approval) bool { return a.User == who.User }) {
		return nil, conflict("you have already approved this change")
	}
	rec.By = append(rec.By, Approval{User: who.User, At: s.now(), Comment: comment})
	b, _ := json.Marshal(rec)
	if len(rec.By) < max(1, rec.Need) {
		if err := s.d.Store.Decide(s.sc(), id, StatusPending, string(b), who.User, "", s.now()); err != nil {
			return nil, mapErr(err)
		}
		ch.Approvals = string(b)
		c := changeOf(*ch)
		return &Outcome{Change: &c, Waiting: true, Needs: fmt.Sprintf("%d more approval(s)", rec.Need-len(rec.By))}, nil
	}
	if ch.Action == ActionDefine {
		return s.approveDefine(ctx, who, ch, string(b))
	}
	// Made as a whole, by the person who asked, approved by those named; the
	// layers are checked again because they may have changed while it waited.
	in := Place{Project: ch.Project, Service: ch.Service, Environment: ch.Environment, Zone: ch.Zone}
	cur, err := s.layerSet(Place{Project: ch.Project, Service: ch.Service}, ch.Name)
	if err != nil {
		return nil, err
	}
	key := store.AppConfigLayer{Project: ch.Project, Service: ch.Service, Name: ch.Name, Environment: in.Environment, Zone: in.Zone, Value: ch.New, UpdatedBy: ch.Actor, UpdatedAt: s.now()}
	unset := ch.Action == ActionUnset
	if err := appconfig.CheckLayers(toLayers(proposeLayers(cur, key, unset))); err != nil {
		return nil, conflict("%v", err)
	}
	ch.Old = ""
	for _, l := range cur {
		if l.Service == key.Service && l.Environment == key.Environment && l.Zone == key.Zone {
			ch.Old = l.Value
		}
	}
	ch.Approvals = string(b)
	prot, _ := s.protected(ch.Environment)
	return s.apply(ctx, *ch, key, unset, prot, id, who)
}

// approveDefine makes a waiting change of a definition, as it was asked for.
func (s *Service) approveDefine(ctx context.Context, who Actor, ch *store.AppConfigChange, approvals string) (*Outcome, error) {
	var d appconfig.Def
	if err := json.Unmarshal([]byte(ch.New), &d); err != nil {
		return nil, err
	}
	if err := d.Check(); err != nil {
		return nil, invalid("%v", err)
	}
	layers, err := s.d.Store.Layers(s.sc(), ch.Project, ch.Service, d.Name)
	if err != nil {
		return nil, err
	}
	if err := fitLayers(d, layers); err != nil {
		return nil, err
	}
	if _, err := s.putDef(ctx, who, Place{Project: ch.Project, Service: ch.Service}, d, ch.Reason, ch.ID); err != nil {
		return nil, err
	}
	if err := s.d.Store.Decide(s.sc(), ch.ID, StatusApplied, approvals, who.User, "", s.now()); err != nil {
		return nil, mapErr(err)
	}
	done, err := s.d.Store.Change(s.sc(), ch.ID)
	if err != nil {
		return nil, err
	}
	c := changeOf(*done)
	return &Outcome{Change: &c}, nil
}

// Reject turns a waiting change down.
func (s *Service) Reject(ctx context.Context, who Actor, project string, id int64, comment string) (*Change, error) {
	ch, err := s.waiting(project, id)
	if err != nil {
		return nil, err
	}
	if err := s.mayDecide(ch, who.User, who.Groups); err != nil {
		return nil, err
	}
	return s.finish(ch, StatusRejected, who.User, comment)
}

// Withdraw lets the person who asked take the request back.
func (s *Service) Withdraw(ctx context.Context, who Actor, project string, id int64) (*Change, error) {
	ch, err := s.waiting(project, id)
	if err != nil {
		return nil, err
	}
	if ch.Status != StatusPending {
		return nil, conflict("the change is %s, not waiting", ch.Status)
	}
	if ch.Actor != who.User {
		return nil, refused("only %s, who asked for it, may withdraw it", ch.Actor)
	}
	return s.finish(ch, StatusWithdrawn, who.User, "")
}

func (s *Service) finish(ch *store.AppConfigChange, status, by, comment string) (*Change, error) {
	if err := s.d.Store.Decide(s.sc(), ch.ID, status, ch.Approvals, by, comment, s.now()); err != nil {
		return nil, mapErr(err)
	}
	c, err := s.d.Store.Change(s.sc(), ch.ID)
	if err != nil {
		return nil, err
	}
	out := changeOf(*c)
	return &out, nil
}

// Revert goes back over an applied change: the layer returns to the value it
// had before. It is a retreat, so it is never held for an approval, and it is
// a change of its own.
func (s *Service) Revert(ctx context.Context, who Actor, project string, id int64, reason string) (*Outcome, error) {
	ch, err := s.waiting0(project, id)
	if err != nil {
		return nil, err
	}
	if ch.Status != StatusApplied || (ch.Action != ActionSet && ch.Action != ActionUnset) {
		return nil, conflict("only a value that was set or removed can be reverted")
	}
	// Only the latest change of a value may be reverted, and only while the value is still what that change made it:
	// reverting an older change would put back a value that others have since moved on from, and reverting a
	// retreat would be an advance that no approval was asked for.
	if ch.Retreat {
		return nil, conflict("a retreat cannot be reverted: set the value again, which asks for approval where it is protected")
	}
	last, err := s.lastApplied(ch.Project, ch.Service, ch.Environment, ch.Zone, ch.Name)
	if err != nil {
		return nil, err
	}
	if last == nil || last.ID != ch.ID {
		return nil, conflict("only the latest change of a value can be reverted: this one was followed by another")
	}
	cur, err := s.d.Store.Layers(s.sc(), ch.Project, ch.Service, ch.Name)
	if err != nil {
		return nil, err
	}
	now := ""
	for _, l := range cur {
		if l.Service == ch.Service && l.Environment == ch.Environment && l.Zone == ch.Zone {
			now = l.Value
		}
	}
	if now != ch.New {
		return nil, conflict("the value is not what this change made it, so there is nothing to revert")
	}
	return s.revertTo(ctx, who, ch, reason)
}

func (s *Service) waiting0(project string, id int64) (*store.AppConfigChange, error) {
	return s.waiting(project, id)
}

func (s *Service) revertTo(ctx context.Context, who Actor, ch *store.AppConfigChange, reason string) (*Outcome, error) {
	key := store.AppConfigLayer{Project: ch.Project, Service: ch.Service, Name: ch.Name, Environment: ch.Environment, Zone: ch.Zone, Value: ch.Old, UpdatedBy: who.User, UpdatedAt: s.now()}
	unset := ch.Old == ""
	cur, err := s.d.Store.Layers(s.sc(), ch.Project, ch.Service, ch.Name)
	if err != nil {
		return nil, err
	}
	if err := appconfig.CheckLayers(toLayers(proposeLayers(cur, key, unset))); err != nil {
		return nil, conflict("%v", err)
	}
	nc := store.AppConfigChange{At: s.now(), Project: ch.Project, Service: ch.Service, Environment: ch.Environment, Zone: ch.Zone, Name: ch.Name,
		Action: ActionSet, Actor: who.User, Reason: "revert of change " + itoa(ch.ID) + ": " + reason, Via: who.Via, Retreat: true, Approvals: "{}", New: ch.Old}
	if unset {
		nc.Action = ActionUnset
	}
	for _, l := range cur {
		if l.Service == key.Service && l.Environment == key.Environment && l.Zone == key.Zone {
			nc.Old = l.Value
		}
	}
	prot, _ := s.protected(ch.Environment)
	return s.apply(ctx, nc, key, unset, prot, 0, who)
}

func itoa(n int64) string { return fmt.Sprintf("%d", n) }

// RetreatInput names a value to take back to a safe state.
type RetreatInput struct {
	Place
	Owner  string
	Name   string
	Reason string
}

// Retreat takes a value back to its declared safe value or, with none, to the
// value before its last change. It is never held for an approval and is
// always recorded.
func (s *Service) Retreat(ctx context.Context, who Actor, in RetreatInput) (*Outcome, error) {
	if err := in.Place.check(false); err != nil {
		return nil, err
	}
	svc, err := serviceOf(in.Place, in.Owner)
	if err != nil {
		return nil, err
	}
	def, err := s.def(in.Place, in.Name)
	if err != nil {
		return nil, err
	}
	if def.Safe != nil {
		return s.Set(ctx, who, SetInput{Place: in.Place, Owner: in.Owner, Name: in.Name, Value: def.Safe, Reason: in.Reason, Retreat: true})
	}
	last, err := s.lastApplied(in.Project, svc, in.Environment, in.Zone, in.Name)
	if err != nil {
		return nil, err
	}
	if last == nil || last.Retreat {
		return nil, conflict("%s has no declared safe value and no earlier value to go back to: declare a safe value", in.Name)
	}
	if last.Old == "" {
		return s.Set(ctx, who, SetInput{Place: in.Place, Owner: in.Owner, Name: in.Name, Unset: true, Reason: in.Reason, Retreat: true})
	}
	return s.Set(ctx, who, SetInput{Place: in.Place, Owner: in.Owner, Name: in.Name, Value: jsonAny(last.Old), Reason: in.Reason, Retreat: true})
}
