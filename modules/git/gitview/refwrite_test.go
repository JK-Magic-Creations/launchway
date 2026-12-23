package gitview_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A write of a ref alone is checked: what a branch or a tag may be made at, removed or renamed to, and nothing that is neither.
func TestAWriteOfARefIsRefusedUnlessItIsOne(t *testing.T) {
	for _, taken := range []gitview.RefWrite{
		{Name: "refs/heads/topic", From: "main"},
		{Name: "refs/tags/v1", From: "main", Message: "The first"},
		{Name: "refs/heads/topic", Delete: true},
		{Name: "refs/tags/v1", Delete: true},
		{Name: "refs/heads/feature", Gone: "refs/heads/topic"},
	} {
		if _, err := (gitview.Write{Ref: &taken}).Check(); err != nil {
			t.Errorf("%+v: %v", taken, err)
		}
	}
	for _, refused := range []gitview.RefWrite{
		{Name: "topic", From: "main"},
		{Name: "refs/notes/n", From: "main"},
		{Name: "refs/heads/refs/x", From: "main"},
		{Name: "refs/heads/a..b", From: "main"},
		{Name: "refs/heads/topic"},
		{Name: "refs/heads/topic", From: "a..b"},
		{Name: "refs/heads/topic", From: "main", Message: "a branch has none"},
		{Name: "refs/tags/v1", From: "main", Message: "a\x00b"},
		{Name: "refs/heads/topic", Delete: true, From: "main"},
		{Name: "refs/heads/topic", Gone: "refs/heads/topic"},
		{Name: "refs/heads/topic", Gone: "refs/tags/v1"},
		{Name: "refs/tags/v2", Gone: "refs/heads/topic"},
		{Name: "refs/heads/topic", Gone: "elsewhere"},
		{Name: "refs/heads/b", Gone: "refs/heads/a", From: "main"},
	} {
		if _, err := (gitview.Write{Ref: &refused}).Check(); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("%+v: %v", refused, err)
		}
	}
}

// An archive is a zip or a tar.gz under a folder of a plain name.
func TestAnArchiveIsAskedForInAFormatAndAFolderTheServerMakes(t *testing.T) {
	for _, format := range []string{"zip", "tar.gz"} {
		if err := (gitview.ArchiveQuery{Format: format, Folder: "payments-main"}).Check(); err != nil {
			t.Errorf("%s: %v", format, err)
		}
	}
	for _, q := range []gitview.ArchiveQuery{
		{Format: "rar", Folder: "a"}, {Format: "zip"}, {Format: "zip", Folder: ".."}, {Format: "zip", Folder: "a/b"}, {Format: "zip", Folder: "a\nb"},
	} {
		if err := q.Check(); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("%+v: %v", q, err)
		}
	}
}

// A refusal says its sentence and is the reason it was made for, and a commit whose outcome is not known says that.
func TestARefusalSaysItsSentence(t *testing.T) {
	err := gitview.Invalid("%q is not a branch", "x")
	t.Log(err) // the sentence
	if !errors.Is(err, gitview.ErrInvalid) {
		t.Errorf("the refusal: %v", err)
	}
}

// Places are bounded for the server and for each Organization, and a place given back twice is one place.
func TestPlacesAreBoundedForTheServerAndForEachOrganization(t *testing.T) {
	p := gitview.NewPlaces(2, 1, clock.NewFake(time.Unix(1_800_000_000, 0)))
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	first, ok := p.Enter(a)
	if !ok {
		t.Fatal("no first place")
	}
	if _, ok = p.Enter(a); ok {
		t.Error("an Organization took two")
	}
	if _, ok = p.Enter(b); !ok {
		t.Error("no second place")
	}
	if _, ok = p.Enter(c); ok {
		t.Error("a third place of two")
	}
	first()
	first()
	if _, ok = p.Enter(c); !ok {
		t.Error("a place given back is not free")
	}
	if _, ok = p.Enter(a); ok {
		t.Error("a place given back twice is two")
	}
}
