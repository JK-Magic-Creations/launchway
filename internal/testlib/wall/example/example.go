// Package example is the data of a tiny module: what the wall suite (package wall) is run on, and what the example module
// (package examplemodule) is built from. It has three tables behind the wall (notes; tags of a note, partitioned, which go with
// their note; and reads, the count of reads of each note),
// its queries and the functions that use them. It is test code: no product imports it.
//
// Every function that works for an Organization takes the unit of work the kernel made for it (kernel/work), never the
// Organization's scope: the unit names the Organization, carries the transaction bound to it, and records what changed. A
// function that changes a note records an entry of the module's own kind in the same transaction; the count of reads is
// bookkeeping, which the module's manifest declares, and changes with no entry.
package example

import (
	"context"
	"embed"
	"io/fs"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Name is the module's name: the name of its migration source and of the one database schema it owns.
const Name = "example"

// The kinds of entry the module records.
const (
	// KindNoteAdded is the entry of the ledger a new note leaves.
	KindNoteAdded entry.Kind = "example.note_added"
	// KindNoteRenamed is the entry a change of a note's text leaves.
	KindNoteRenamed entry.Kind = "example.note_renamed"
	// KindNoteDeleted is the entry a deleted note leaves; its tags go with it.
	KindNoteDeleted entry.Kind = "example.note_deleted"
	// KindNoteTagged is the entry a new tag of a note leaves.
	KindNoteTagged entry.Kind = "example.note_tagged"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations are the module's tables, in the shape of module.Migrations (and of wall.Migrations): the example module (package
// examplemodule) hands them to the kernel in its manifest. This package names neither type: the module part imports parts of the
// kernel whose own tests use these tables, and the wall suite's own tests use them too.
func Migrations() struct {
	FS  fs.FS
	Dir string
} {
	return struct {
		FS  fs.FS
		Dir string
	}{FS: migrations}
}

// Kinds are the kinds of entry the module records.
func Kinds() []entry.Spec {
	return []entry.Spec{
		{Kind: KindNoteAdded, Explain: "A note was added."},
		{Kind: KindNoteRenamed, Explain: "The text of a note was changed."},
		{Kind: KindNoteDeleted, Explain: "A note was deleted, with its tags."},
		{Kind: KindNoteTagged, Explain: "A note was given a tag."},
	}
}

// Note is a note of an Organization.
type Note struct {
	ID        uuid.UUID
	Body      string
	CreatedAt time.Time
}

func fromRow(r notesdb.ExampleNote) Note { return Note{ID: r.ID, Body: r.Body, CreatedAt: r.CreatedAt} }

// Add writes a note for the unit's Organization, and the entry that says so.
func Add(ctx context.Context, u *work.Unit, body string) (Note, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Note{}, err
	}
	row, err := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: id, Body: body})
	if err != nil {
		return Note{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindNoteAdded, Target: entry.Ref{Kind: "example.note", ID: id}}); err != nil {
		return Note{}, err
	}
	return fromRow(row), nil
}

// Get reads one note of the unit's Organization; tenancy.IsNoRows says there is none. When the unit may write, the read is
// counted (bookkeeping, no entry).
func Get(ctx context.Context, u *work.Unit, id uuid.UUID) (Note, error) {
	q := notesdb.New(u.Tx())
	row, err := q.GetNote(ctx, notesdb.GetNoteParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return Note{}, err
	}
	if !u.ReadOnly() {
		if err = q.CountRead(ctx, notesdb.CountReadParams{OrgID: u.Organization(), ID: id}); err != nil {
			return Note{}, err
		}
	}
	return fromRow(row), nil
}

// Rename changes the text of a note of the unit's Organization, and records it; it says whether there was such a note.
func Rename(ctx context.Context, u *work.Unit, id uuid.UUID, body string) (bool, error) {
	n, err := notesdb.New(u.Tx()).RenameNote(ctx, notesdb.RenameNoteParams{OrgID: u.Organization(), ID: id, Body: body})
	if err != nil || n == 0 {
		return false, err
	}
	return true, u.Record(ctx, entry.Entry{Kind: KindNoteRenamed, Target: entry.Ref{Kind: "example.note", ID: id}})
}

// Delete deletes a note of the unit's Organization and its tags, and records it; it says whether there was such a note.
func Delete(ctx context.Context, u *work.Unit, id uuid.UUID) (bool, error) {
	n, err := notesdb.New(u.Tx()).DeleteNote(ctx, notesdb.DeleteNoteParams{OrgID: u.Organization(), ID: id})
	if err != nil || n == 0 {
		return false, err
	}
	return true, u.Record(ctx, entry.Entry{Kind: KindNoteDeleted, Target: entry.Ref{Kind: "example.note", ID: id}})
}

// Tag gives a note of the unit's Organization a tag, and records it.
func Tag(ctx context.Context, u *work.Unit, note uuid.UUID, tag string) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err = notesdb.New(u.Tx()).AddTag(ctx, notesdb.AddTagParams{OrgID: u.Organization(), ID: id, NoteID: note, Tag: tag}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindNoteTagged, Target: entry.Ref{Kind: "example.note", ID: note}})
}

// Tags lists the tags of a note of the unit's Organization.
func Tags(ctx context.Context, u *work.Unit, note uuid.UUID) ([]string, error) {
	rows, err := notesdb.New(u.Tx()).TagsOf(ctx, notesdb.TagsOfParams{OrgID: u.Organization(), NoteID: note})
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Tag)
	}
	return out, err
}

// Reads is how many times a note was read with Get.
func Reads(ctx context.Context, u *work.Unit, id uuid.UUID) (int64, error) {
	return notesdb.New(u.Tx()).ReadsOf(ctx, notesdb.ReadsOfParams{OrgID: u.Organization(), ID: id})
}

// List reads a page of the notes of the unit's Organization, oldest first, after the note with id after (the zero id for the
// first page).
func List(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Note, error) {
	rows, err := notesdb.New(u.Tx()).ListNotes(ctx, notesdb.ListNotesParams{OrgID: u.Organization(), AfterID: after, PageSize: size})
	out := make([]Note, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, err
}

// Erase removes a batch of what the module keeps of the Organization being deleted, and says whether none is left.
func Erase(ctx context.Context, e *work.Erasure, batch int32) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := notesdb.New(tx)
		notes, nerr := q.EraseNotes(ctx, notesdb.EraseNotesParams{OrgID: e.Organization(), Batch: batch})
		if nerr != nil {
			return nerr
		}
		reads, rerr := q.EraseReads(ctx, notesdb.EraseReadsParams{OrgID: e.Organization(), Batch: batch})
		done = notes < int64(batch) && reads < int64(batch)
		return rerr
	})
	return done, err
}
