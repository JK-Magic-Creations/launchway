package eval

import (
	"slices"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestSafeguardsResolveWithLocks(t *testing.T) {
	defaults := Safeguards{RequireReason: true, RequireApproval: false, Approvals: 1, WatchMinutes: 10}
	r := Resolve(defaults, []Layer{
		{Where: "organization", Setting: Setting{RequireApproval: ptr(true), Approvals: ptr(2), Locked: []string{GuardApproval, "nonsense"}}},
		{Where: "project acme-web", Setting: Setting{RequireApproval: ptr(false), RequireReason: ptr(false), WatchMinutes: ptr(-5), Locked: []string{GuardApproval}}},
	})
	if !r.RequireApproval || r.Approvals != 2 || r.RequireReason || r.WatchMinutes != 0 {
		t.Fatalf("resolved %+v", r.Safeguards)
	}
	if r.From[GuardApproval] != "organization" || r.From[GuardReason] != "project acme-web" || r.From[GuardApprovals] != "organization" {
		t.Errorf("from %v", r.From)
	}
	if r.LockedBy[GuardApproval] != "organization" || len(r.LockedBy) != 1 {
		t.Errorf("locked by %v", r.LockedBy)
	}
	zero := Resolve(Safeguards{}, []Layer{{Where: "x", Setting: Setting{Approvals: ptr(0)}}})
	if zero.Approvals != 1 {
		t.Errorf("approvals is at least one, got %d", zero.Approvals)
	}
	if Resolve(Safeguards{}, nil).Approvals != 1 || Resolve(Safeguards{}, nil).From[GuardWatch] != "default" {
		t.Error("defaults")
	}
}

func TestRelaxes(t *testing.T) {
	cur := Safeguards{RequireReason: true, RequireApproval: true, Approvals: 2, WatchMinutes: 30}
	got := Setting{RequireReason: ptr(false), RequireApproval: ptr(false), Approvals: ptr(1), WatchMinutes: ptr(5)}.Relaxes(cur)
	if !slices.Equal(got, GuardNames()) {
		t.Errorf("relaxes %v", got)
	}
	if got := (Setting{RequireReason: ptr(true), Approvals: ptr(3), WatchMinutes: ptr(60)}).Relaxes(cur); len(got) != 0 {
		t.Errorf("tightening relaxes %v", got)
	}
	if got := (Setting{}).Relaxes(cur); len(got) != 0 {
		t.Errorf("nothing set relaxes %v", got)
	}
}
