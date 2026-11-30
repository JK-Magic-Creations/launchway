package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// putPolicy stores a policy object at the next revision, or marks it deleted.
func putPolicy(t *testing.T, c *store.Config, sc store.Scope, create, del []string) {
	t.Helper()
	base, err := c.Revision(sc)
	if err != nil {
		t.Fatal(err)
	}
	_, committed, err := c.Write(sc, base, 1, func(tx *store.ConfigTx, next int64) (bool, error) {
		for _, n := range create {
			o, err := tx.Object("policy", n)
			if err != nil {
				return false, err
			}
			spec := json.RawMessage(fmt.Sprintf(`{"at":%d}`, next))
			if o == nil {
				err = tx.Create(store.ConfigObject{Kind: "policy", Name: n, Spec: spec}, 1, "t")
			} else {
				err = tx.Update(store.ConfigObject{Kind: "policy", Name: n, Spec: spec, Version: o.Version + 1}, 1, "t")
			}
			if err != nil {
				return false, err
			}
		}
		for _, n := range del {
			o, err := tx.Object("policy", n)
			if err != nil || o == nil {
				return false, fmt.Errorf("no %s: %v", n, err)
			}
			if err := tx.MarkDeleted("policy", n, o.Version+1, 1, "t"); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	if err != nil || !committed {
		t.Fatalf("write: %v committed=%v", err, committed)
	}
}

func livePolicies(objs []store.ConfigObject) string {
	var live []string
	for _, o := range objs {
		if o.DeletedAt == 0 {
			live = append(live, o.Name)
		}
	}
	return strings.Join(live, ",")
}

// A write that commits between two pages of a snapshot replaces the policy "d-gate-old" (on a later page, so it is read
// already deleted) with "a-gate-new" (on an earlier page, already passed): reading on would give a set in which neither
// exists, a configuration that was never stored. The snapshot must be one that was.
func TestConfigSnapshotNeverMixesTwoRevisionsAcrossAPageBoundary(t *testing.T) {
	pt := openPathBases(t)
	c := store.NewConfig(pt.env)
	sc := pt.a
	putPolicy(t, c, sc, []string{"b1", "c1", "d-gate-old", "e1"}, nil)
	store.LowerPagedReads(t, 2, 1000)

	fired := 0
	store.AfterReadPage(t, func() {
		fired++
		if fired == 1 {
			putPolicy(t, c, sc, []string{"a-gate-new"}, []string{"d-gate-old"})
		}
	})
	rev, objs, err := c.Snapshot(sc)
	if err != nil {
		t.Fatal(err)
	}
	got := livePolicies(objs)
	switch rev {
	case 1:
		if got != "b1,c1,d-gate-old,e1" {
			t.Errorf("revision 1 read as %q", got)
		}
	case 2:
		if got != "a-gate-new,b1,c1,e1" {
			t.Errorf("revision 2 read as %q", got)
		}
	default:
		t.Fatalf("revision %d", rev)
	}
	if !strings.Contains(got, "gate") {
		t.Fatalf("a snapshot at revision %d with no gate at all: %q", rev, got)
	}
}

// A configuration that never stops changing gives no snapshot: the typed error, and nothing a caller could use.
func TestConfigSnapshotOfAConfigurationThatKeepsChangingFails(t *testing.T) {
	pt := openPathBases(t)
	c := store.NewConfig(pt.env)
	sc := pt.a
	putPolicy(t, c, sc, []string{"b1", "c1", "d1", "e1"}, nil)
	store.LowerPagedReads(t, 2, 1000)
	store.AfterReadPage(t, func() { putPolicy(t, c, sc, []string{"b1"}, nil) })
	rev, objs, err := c.Snapshot(sc)
	if !errors.Is(err, store.ErrConfigChurn) {
		t.Fatalf("want ErrConfigChurn, got %v", err)
	}
	if objs != nil || rev != 0 {
		t.Errorf("a failed snapshot returned revision %d and %d objects", rev, len(objs))
	}
}

// A snapshot of a configuration nobody changes is one read, and the revision it names is the one it was at.
func TestConfigSnapshotOfAQuietConfiguration(t *testing.T) {
	pt := openPathBases(t)
	c := store.NewConfig(pt.env)
	sc := pt.a
	putPolicy(t, c, sc, []string{"b1", "c1", "d1", "e1", "f1"}, nil)
	store.LowerPagedReads(t, 2, 1000)
	rev, objs, err := c.Snapshot(sc)
	if err != nil || rev != 1 || len(objs) != 5 {
		t.Fatalf("rev %d, %d objects, %v", rev, len(objs), err)
	}
}
