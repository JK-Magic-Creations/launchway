package blob_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestAPlacementNamesTheStoreForAKindAndAnOrganization(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()}); !errors.Is(err, blob.ErrNoPlacement) {
		t.Fatalf("a kind with no placement: %v", err)
	}
	if _, err := w.Svc.Placement(ctx, w.A, blob.KindSource); !errors.Is(err, blob.ErrNoPlacement) {
		t.Errorf("Placement: %v", err)
	}
	p, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, RetentionDays: 7})
	if err != nil || p.Generation != 1 || p.SealMode != blob.SealHosted || len(p.AllowedStores) != 1 {
		t.Fatalf("SetPlacement: %+v, %v", p, err)
	}
	if _, err = w.Svc.SetPlacement(ctx, w.B, blob.Placement{Kind: blob.KindSource, Store: S3Store}); err != nil {
		t.Fatal(err)
	}
	twoOrganizationsTwoStores(t, w)
}

func TestAPlacementIsRefusedForAStoreItsOwnPolicyForbids(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	for name, p := range map[string]blob.Placement{
		"a store that is not registered":  {Kind: blob.KindSource, Store: "nowhere"},
		"a store outside the allowed":     {Kind: blob.KindSource, Store: FSStore, AllowedStores: []string{S3Store}},
		"a store in a forbidden region":   {Kind: blob.KindSource, Store: FSStore, AllowedRegions: []string{"eu"}},
		"an allowed store not registered": {Kind: blob.KindSource, Store: FSStore, AllowedStores: []string{FSStore, "elsewhere"}},
		"a bad seal mode":                 {Kind: blob.KindSource, Store: FSStore, SealMode: "both"},
		"a retention beyond a century":    {Kind: blob.KindSource, Store: FSStore, RetentionDays: 40000},
	} {
		if _, err := w.Svc.SetPlacement(ctx, w.A, p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if list, err := w.Svc.Placements(ctx, w.A); err != nil || len(list) != 0 {
		t.Errorf("a refused placement was written: %+v, %v", list, err)
	}
}

func TestAForbiddenStoreIsNeverWritten(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, AllowedStores: []string{FSStore, SecondFS}, AllowedRegions: []string{"us", "eu"}}); err != nil {
		t.Fatal(err)
	}
	data := content(1000)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1000, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	// The policy changes while the session is open: the store it pinned is no longer allowed.
	if _, err = w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: SecondFS, AllowedStores: []string{SecondFS}, AllowedRegions: []string{"eu"}}); !errors.Is(err, blob.ErrPlacementInUse) {
		t.Fatalf("a policy that drops the store of an open upload: %v", err)
	}
	// A change made by a path that does not look (a repair of the rows, say) is still not obeyed by the upload.
	err = runIn(t, w.A, func(tx tenancy.Tx) error {
		_, uerr := blobdb.New(tx).UpdatePlacement(ctx, blobdb.UpdatePlacementParams{OrgID: w.A.Organization().ID(), KindName: blob.KindSource, Generation: 1, Store: SecondFS,
			AllowedStores: []string{SecondFS}, AllowedRegions: []string{"eu"}, SealMode: blob.SealHosted, Now: w.Clock.Now()})
		return uerr
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(data), 1000, store.SHA256Hex(data))
	if !errors.Is(err, blob.ErrForbiddenStore) {
		t.Fatalf("a part to a store the policy no longer allows: %v", err)
	}
	if _, err = w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, store.SHA256Hex(data), 0); !errors.Is(err, blob.ErrForbiddenStore) {
		t.Errorf("a URL to it: %v", err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrIncomplete) {
		t.Errorf("a commit: %v", err)
	}
	for _, f := range storedFiles(t, w.FSDir) {
		if strings.HasPrefix(f, "objects/") {
			t.Errorf("%s was written to the store that is forbidden", f)
		}
	}
	// New sessions go to the store the policy allows.
	o := w.Upload(w.A, blob.KindSource, data, 0)
	if o.Store != SecondFS {
		t.Errorf("the new object is in %q", o.Store)
	}
}

func TestAStoreWithLiveObjectsCannotLeaveThePolicy(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore}); err != nil {
		t.Fatal(err)
	}
	o := w.Upload(w.A, blob.KindSource, content(10), 0)
	_, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: SecondFS})
	if !errors.Is(err, blob.ErrPlacementInUse) {
		t.Fatalf("moving the placement: %v", err)
	}
	if err = w.Svc.RequestMove(ctx, w.A, blob.KindSource, SecondFS); !errors.Is(err, blob.ErrForbiddenStore) {
		t.Errorf("a move to a store the policy does not allow: %v", err)
	}
	if err = w.Svc.RequestMove(ctx, w.A, blob.KindSource, "nowhere"); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a move to a store that is not registered: %v", err)
	}
	// Adding a store to the policy is not leaving one.
	p, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, AllowedStores: []string{FSStore, SecondFS}})
	if err != nil || p.Generation != 2 {
		t.Fatalf("adding a store: %+v, %v", p, err)
	}
	if err = w.Svc.RequestMove(ctx, w.A, blob.KindSource, SecondFS); !errors.Is(err, blob.ErrNotImplemented) {
		t.Errorf("a move to an allowed store: %v", err)
	}
	if _, err = w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, AllowedStores: []string{FSStore}, AllowedRegions: []string{"eu"}}); !errors.Is(err, blob.ErrForbiddenStore) {
		t.Errorf("a region that excludes the store of the objects: %v", err)
	}
	// Once nothing lives in it the store may go.
	if err = w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: SecondFS}); err != nil {
		t.Errorf("moving the placement of a kind with no live object: %v", err)
	}
}

func TestAChangeOfAPlacementNamesTheGenerationItRead(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	p, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindLog, Store: FSStore})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindLog, Store: FSStore, RetentionDays: 1, Generation: p.Generation}); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindLog, Store: FSStore, RetentionDays: 2, Generation: p.Generation}); !errors.Is(err, blob.ErrBusy) {
		t.Errorf("a change made from a stale read: %v", err)
	}
}

func TestSealModesOfAPlacementDecideWhoMaySeal(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	h := newHolder()
	for mode, want := range map[string]struct{ hosted, client bool }{blob.SealHosted: {true, false}, blob.SealClient: {false, true}} {
		if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, SealMode: mode}); err != nil {
			t.Fatal(err)
		}
		_, herr := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: h})
		_, cerr := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: h, Client: true, Envelope: []byte("k")})
		if (herr == nil) != want.hosted || (cerr == nil) != want.client {
			t.Errorf("%s: hosted %v, client %v", mode, herr, cerr)
		}
		if herr != nil && !errors.Is(herr, blob.ErrSealMode) || cerr != nil && !errors.Is(cerr, blob.ErrSealMode) {
			t.Errorf("%s: the refusals are %v and %v", mode, herr, cerr)
		}
	}
}

func TestThePlacementModeEitherNoLongerExists(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	if _, err := w.Svc.SetPlacement(t.Context(), w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, SealMode: "either"}); !errors.Is(err, blob.ErrInvalid) {
		t.Fatalf("a placement that lets the uploader choose who seals: %v", err)
	}
}

func TestAStoreBehindTheCustomersAgentNeverCarriesBytes(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := t.Context()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: AgentStore, SealMode: blob.SealClient}); err != nil {
		t.Fatal(err)
	}
	data := content(300)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 300, Holder: newHolder(), Client: true, Envelope: []byte("wrapped")})
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Direct {
		t.Error("an upload to the agent is not direct")
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(data), sess.StoredSize, store.SHA256Hex(data)); !errors.Is(err, blob.ErrNeedsDirect) {
		t.Errorf("the control plane carried a part: %v", err)
	}
	g, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, store.SHA256Hex(data), 0)
	if err != nil || g.Mode != blob.ModeDirect || g.Method != "PUT" {
		t.Fatalf("the grant: %+v, %v", g, err)
	}
	if _, err = w.Svc.ConfirmPart(ctx, w.A, sess.ID, 1); !errors.Is(err, blob.ErrIncomplete) {
		t.Errorf("a part confirmed before it arrived: %v", err)
	}
	up, ok := w.Agent.UploadFor(storeKeyOf(t, w, sess.ID))
	if !ok {
		t.Fatal("no upload at the agent")
	}
	if err = w.Agent.Land(up, 1, sess.StoredSize, store.SHA256Hex(data)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.ConfirmPart(ctx, w.A, sess.ID, 1); err != nil {
		t.Fatal(err)
	}
	agentObjectIsReadAndRemoved(t, w, sess)
}

// agentObjectIsReadAndRemoved commits the session at the agent and checks that nothing is read or removed by this process.
func agentObjectIsReadAndRemoved(t *testing.T, w *testWorld, sess blob.Session) {
	t.Helper()
	ctx := t.Context()
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil || o.Store != AgentStore || o.SealMode != blob.SealClient {
		t.Fatalf("commit: %+v, %v", o, err)
	}
	if _, err = w.Svc.Open(ctx, w.A, o.ID, 0, -1); !errors.Is(err, blob.ErrNeedsDirect) {
		t.Errorf("the control plane read from the agent: %v", err)
	}
	dg, err := w.Svc.IssueDownload(ctx, w.A, o.ID, 0)
	if err != nil || dg.Mode != blob.ModeDirect || dg.Method != "GET" {
		t.Errorf("the download grant: %+v, %v", dg, err)
	}
	if err = w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	if w.Agent.Objects() != 0 {
		t.Error("the object is still at the agent after its removal")
	}
}

// twoOrganizationsTwoStores checks that A's objects are in the filesystem and B's in S3, as their placements say.
func twoOrganizationsTwoStores(t *testing.T, w *testWorld) {
	t.Helper()
	ctx := t.Context()
	a := w.Upload(w.A, blob.KindSource, content(100), 0)
	b := w.Upload(w.B, blob.KindSource, content(100), 0)
	if a.Store != FSStore || b.Store != S3Store {
		t.Errorf("A is in %q, B in %q", a.Store, b.Store)
	}
	if len(w.Fake.Objects()) != 1 || countFiles(t, w.FSDir) != 1 {
		t.Errorf("the stores hold %d and %d objects", len(w.Fake.Objects()), countFiles(t, w.FSDir))
	}
	list, err := w.Svc.Placements(ctx, w.A)
	if err != nil || len(list) != 1 || list[0].Kind != blob.KindSource {
		t.Errorf("Placements: %+v, %v", list, err)
	}
	if got, gerr := w.Svc.Placements(ctx, w.B); gerr != nil || len(got) != 1 {
		t.Errorf("B's placements: %+v, %v", got, gerr)
	}
}
