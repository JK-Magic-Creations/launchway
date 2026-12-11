// Package example is a tiny module that shows what a module is made of, and what the wall suite (package wall) is run on.
// It has one table that is behind the wall (notes), three queries, and three functions. It is test code: no product
// imports it.
//
// What a module imports from the kernel is two things: tenancy, for the door (InOrg), the Scope every function takes and the
// Tx the generated queries run on; and module, for the migrations it hands the kernel. It imports no database driver, and
// the import rules refuse it the data layer. A function that works for an Organization takes the Scope as its second
// parameter, after the context, always; leaving it out does not compile.
package example

import (
	"context"
	"embed"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Name is the module's name: the name of its migration source and of the one database schema it owns.
const Name = "example"

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations is what the module hands the kernel to register its tables.
func Migrations() module.Migrations { return module.Migrations{FS: migrations} }

// Note is a note of an Organization.
type Note struct {
	ID        uuid.UUID
	Body      string
	CreatedAt time.Time
}

func fromRow(r notesdb.ExampleNote) Note { return Note{ID: r.ID, Body: r.Body, CreatedAt: r.CreatedAt} }

// Add writes a note for the Organization of the scope.
func Add(ctx context.Context, scope tenancy.Scope, body string) (Note, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Note{}, err
	}
	var out Note
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		row, aerr := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: scope.Organization().ID(), ID: id, Body: body})
		out = fromRow(row)
		return aerr
	})
	return out, err
}

// Get reads one note of the Organization of the scope; tenancy.IsNoRows says there is none.
func Get(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (Note, error) {
	var out Note
	err := tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := notesdb.New(tx).GetNote(ctx, notesdb.GetNoteParams{OrgID: scope.Organization().ID(), ID: id})
		out = fromRow(row)
		return err
	})
	return out, err
}

// List reads a page of the notes of the Organization of the scope, oldest first, after the note with id after (the zero id
// for the first page).
func List(ctx context.Context, scope tenancy.Scope, after uuid.UUID, size int32) ([]Note, error) {
	var out []Note
	err := tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := notesdb.New(tx).ListNotes(ctx, notesdb.ListNotesParams{OrgID: scope.Organization().ID(), AfterID: after, PageSize: size})
		for _, r := range rows {
			out = append(out, fromRow(r))
		}
		return err
	})
	return out, err
}
