package registry_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/registryfix/registryfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// What is uploaded and never named by a manifest says who started it and counts against the Organization's storage for as long as
// it is there, and no longer once it is collected: an upload under way as much as a blob that was finished.
func TestAnUploadNoManifestNamesSaysWhoAndCountsUntilItIsCollected(t *testing.T) {
	w := newWorld(t)
	finished, part := "a layer nobody names", "the first part of an upload"
	w.pushBlob("developer", "acme/app", finished)
	session := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start an upload").Header().Get("Location")
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, session, part), "send a part")

	held := w.usage()
	if held.UsedBytes < int64(len(finished)) || held.HeldBytes < int64(len(part)) || held.HeldObjects < 1 {
		t.Errorf("the storage in use: %+v", held)
	}
	if got := w.startedBy(); got != [2]int64{2, 2} {
		t.Errorf("%d contents, %d of them saying the developer started them, want both of both", got[0], got[1])
	}

	// The collection lets go of the link and then of the content, a day apart; blob storage removes the object once its week of
	// undo has passed.
	for _, wait := range []time.Duration{25 * time.Hour, 25 * time.Hour, 8 * 24 * time.Hour, 25 * time.Hour} {
		w.later(wait)
	}
	if after := w.usage(); after.UsedBytes != 0 || after.HeldBytes != 0 {
		t.Errorf("the storage in use after the collection: %+v", after)
	}
	if got := w.startedBy(); got != [2]int64{} {
		t.Errorf("%d contents left after the collection", got[0])
	}
}

// usage is the storage the Organization uses now.
func (w *world) usage() blob.Usage {
	w.t.Helper()
	w.later(0)
	u, err := w.blobs.Usage(w.t.Context(), w.acme)
	if err != nil {
		w.t.Fatal(err)
	}
	return u
}

// startedBy counts the contents of the Organization, and those that say the developer started them.
func (w *world) startedBy() (n [2]int64) {
	w.t.Helper()
	if err := wall.InOrg(w.t.Context(), w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := registryfixdb.New(tx).ContentsStartedBy(ctx, callers["developer"].id.String())
		n = [2]int64{row.Contents, row.Theirs}
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return n
}
