package objectblob_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/objectblob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func newBlob() *objectblob.Blob {
	b := objectblob.New()
	b.InTx = func(ctx context.Context, _ tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return fn(ctx, nil)
	}
	return b
}

// A growing object takes parts at the place it ends, refuses a part at another place and one after it was ended, and is ended only at the
// size it holds; the note a caller asked to be made with it is made in the transaction the stand-in opens, and its error ends the making.
func TestAGrowingObjectFollowsTheRulesOfTheBlobService(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	noted := uuid.Nil
	g, lease, err := b.CreateGrowing(ctx, tenancy.Scope{}, blob.GrowParams{Kind: "test-log", Note: func(_ context.Context, _ tenancy.Tx, id uuid.UUID, token int64) error {
		noted = id
		if token != 1 {
			t.Errorf("the token of the first lease is %d", token)
		}
		return nil
	}})
	if err != nil || noted != g.ID || lease.Token != 1 {
		t.Fatalf("%+v %+v %v, noted %v", g, lease, err, noted)
	}
	if got, aerr := b.Append(ctx, tenancy.Scope{}, g.ID, 1, 0, bytes.NewReader([]byte("abc")), 3, ""); aerr != nil || got.Received != 3 {
		t.Fatalf("the first part: %+v %v", got, aerr)
	}
	if _, cerr := b.CommitGrowing(ctx, tenancy.Scope{}, g.ID, 1, 9, nil); !errors.Is(cerr, blob.ErrIncomplete) {
		t.Errorf("an end at another size: %v", cerr)
	}
	if done, cerr := b.CommitGrowing(ctx, tenancy.Scope{}, g.ID, 1, 3, nil); cerr != nil || !done.Final || done.Size != 3 {
		t.Errorf("the end: %+v %v", done, cerr)
	}
	if _, aerr := b.Append(ctx, tenancy.Scope{}, g.ID, 1, 3, bytes.NewReader([]byte("x")), 1, ""); !errors.Is(aerr, blob.ErrNotGrowing) {
		t.Errorf("a part after the end: %v", aerr)
	}
}

// An upload is sent in parts of PartSize, ended with its size, and given up; an upload that is not there is not found; the note is made
// with it and its error ends the making.
func TestAnUploadFollowsTheRulesOfTheBlobService(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	holder := blob.Holder{Name: "test", ID: uuid.New()}
	var noted uuid.UUID
	s, err := b.CreateSession(ctx, tenancy.Scope{}, blob.SessionParams{PlainSize: 20, Holder: holder, Note: func(_ context.Context, _ tenancy.Tx, id uuid.UUID) error {
		noted = id
		return nil
	}})
	if err != nil || noted != s.ID || s.Parts != 3 || s.PartSize != objectblob.PartSize || b.Holders[s.ID] != holder {
		t.Fatalf("%+v %v noted %v", s, err, noted)
	}
	if got, gerr := b.GetSession(ctx, tenancy.Scope{}, s.ID); gerr != nil || got.Parts != 3 {
		t.Errorf("the session: %+v %v", got, gerr)
	}
	if info, uerr := b.UploadPart(ctx, tenancy.Scope{}, s.ID, 1, bytes.NewReader(nil), 8, ""); uerr != nil || info.Size != 8 {
		t.Errorf("a part: %+v %v", info, uerr)
	}
	if obj, cerr := b.Commit(ctx, tenancy.Scope{}, s.ID); cerr != nil || obj.PlainSize != 20 {
		t.Errorf("the end: %+v %v", obj, cerr)
	}
}

// A record lets go of an object only if it holds it: another record's letting go changes nothing.
func TestARecordLetsGoOnlyOfWhatItHolds(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	holder := blob.Holder{Name: "test", ID: uuid.New()}
	s, err := b.CreateSession(ctx, tenancy.Scope{}, blob.SessionParams{PlainSize: 1, Holder: holder})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Unlink(ctx, nil, tenancy.Scope{}, s.ID, blob.Holder{Name: "test", ID: uuid.New()}); err != nil || len(b.Unlinked) != 0 {
		t.Errorf("another record's letting go: %v %v", err, b.Unlinked)
	}
	if err = b.Unlink(ctx, nil, tenancy.Scope{}, s.ID, holder); err != nil || len(b.Unlinked) != 1 || b.Unlinked[0] != s.ID {
		t.Errorf("the holder's letting go: %v %v", err, b.Unlinked)
	}
}

// The note of an upload is refused as the blob service refuses it: its error ends the making.
func TestTheNoteOfAnUploadThatIsRefusedEndsTheMaking(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	var err error
	refusal := errors.New("the note was refused")
	if _, err = b.CreateSession(ctx, tenancy.Scope{}, blob.SessionParams{Note: func(context.Context, tenancy.Tx, uuid.UUID) error { return refusal }}); !errors.Is(err, refusal) {
		t.Errorf("a note that is refused: %v", err)
	}
}

// A growing object whose note is refused is not made, and one that is given up is recorded as given up.
func TestAGrowingObjectWhoseNoteIsRefusedIsNotMade(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	var err error
	refusal := errors.New("the note was refused")
	if _, _, err = b.CreateGrowing(ctx, tenancy.Scope{}, blob.GrowParams{Note: func(context.Context, tenancy.Tx, uuid.UUID, int64) error { return refusal }}); !errors.Is(err, refusal) {
		t.Errorf("a note that is refused: %v", err)
	}
	other, _, err := b.CreateGrowing(ctx, tenancy.Scope{}, blob.GrowParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.AbandonGrowing(ctx, tenancy.Scope{}, other.ID, 1); err != nil || len(b.Abandoned) != 1 || b.Abandoned[0] != other.ID {
		t.Errorf("the object given up: %v %v", err, b.Abandoned)
	}
}

// An upload that was given up is not found: no session, no part and no end of it.
func TestAnUploadThatWasGivenUpIsNotFound(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	s, err := b.CreateSession(ctx, tenancy.Scope{}, blob.SessionParams{PlainSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Abort(ctx, tenancy.Scope{}, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, gerr := b.GetSession(ctx, tenancy.Scope{}, s.ID); !errors.Is(gerr, blob.ErrNotFound) {
		t.Errorf("a session that was given up: %v", gerr)
	}
	if _, uerr := b.UploadPart(ctx, tenancy.Scope{}, s.ID, 1, bytes.NewReader(nil), 8, ""); !errors.Is(uerr, blob.ErrNotFound) {
		t.Errorf("a part of an upload given up: %v", uerr)
	}
	if _, cerr := b.Commit(ctx, tenancy.Scope{}, s.ID); !errors.Is(cerr, blob.ErrNotFound) {
		t.Errorf("an end of an upload given up: %v", cerr)
	}
}

// A part of a growing object at another place than its end, and a part of an object that is not there, are refused as the blob service
// refuses them.
func TestAPartAtTheWrongPlaceOrOfNoObjectIsRefused(t *testing.T) {
	b, ctx := newBlob(), t.Context()
	g, _, err := b.CreateGrowing(ctx, tenancy.Scope{}, blob.GrowParams{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Append(ctx, tenancy.Scope{}, g.ID, 1, 0, bytes.NewReader([]byte("abc")), 3, ""); err != nil {
		t.Fatal(err)
	}
	var off *blob.OffsetError
	if _, aerr := b.Append(ctx, tenancy.Scope{}, g.ID, 1, 0, bytes.NewReader([]byte("x")), 1, ""); !errors.As(aerr, &off) || off.Received != 3 {
		t.Errorf("a part at the wrong place: %v", aerr)
	}
	if _, aerr := b.Append(ctx, tenancy.Scope{}, uuid.New(), 1, 0, bytes.NewReader([]byte("x")), 1, ""); !errors.Is(aerr, blob.ErrNotFound) {
		t.Errorf("a part of an object that is not there: %v", aerr)
	}
}
