package core

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// scopeColumn is the name of the column that says which Organization a row belongs to. quality/rules.json names it too
// (migrations.scope_column), and the migration check holds every table to it.
const scopeColumn = "org_id"

// Table is a table of the database, as the catalogue describes it, for the sweep and for the test of the wall.
type Table struct {
	// Schema and Name say which table. A partition is not listed: the table it belongs to is.
	Schema, Name string
	// HasScope is true when the table has the org_id column: it holds rows of Organizations.
	HasScope bool
	// HasID is true when the table has an id column, which the sweep needs to delete in batches.
	HasID bool
	// Walled is true when row-level security is enabled and forced on the table.
	Walled bool
	// CanDelete is true when the login that listed the tables may delete from the table. The application may not delete from
	// the tables that only grow (data.AppendOnly); the sweep deletes an Organization's rows from those it erases on the owner
	// login, and refuses to start when any other table of Organizations is not deletable.
	CanDelete bool
}

// Tables lists the tables of the database from the catalogue, in schema and name order. It reads the catalogue only, with the
// rights of the write login (CanDelete is about that login), and records nothing: a read changes nothing to account for.
func (c *Cell) Tables(ctx context.Context) ([]Table, error) {
	var out []Table
	err := c.housekeep(ctx, true, func(ctx context.Context, tx data.DBTX) error {
		rows, err := tenancydb.New(tx).ListTables(ctx, scopeColumn)
		for _, r := range rows {
			out = append(out, Table{Schema: r.SchemaName, Name: r.TableName, HasScope: r.HasScope, HasID: r.HasID, Walled: r.IsWalled, CanDelete: r.CanDelete})
		}
		return err
	})
	return out, err
}
