package data

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// WallTrigger is one trigger kernel.wall gives a table behind the wall, as the database prints it (pg_get_triggerdef).
type WallTrigger struct {
	Name, Definition string
}

// WallTriggers are the triggers kernel.wall gives a table behind the wall, sorted by name, exactly as the database prints them:
// table is the table ("schema.table"), root the root of its partition tree (the table itself when it is no partition), and leaf
// whether it holds rows (a plain table or a partition, not a partitioned table). The four marks of a write run after each statement
// that inserts, updates, deletes or truncates and name the root; a table that holds rows also has the deferred check at commit,
// queued by the first row the transaction writes. The migration check and the start-up check of the kernel both compare what a
// table has with these, to the letter.
func WallTriggers(table, root string, leaf bool) []WallTrigger {
	mark := func(event, transition string) string {
		return "CREATE TRIGGER unit_written_" + strings.ToLower(event) + " AFTER " + event + " ON " + table + transition +
			" FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written('" + root + "')"
	}
	out := []WallTrigger{}
	if leaf {
		out = append(out, WallTrigger{Name: "unit_commit", Definition: "CREATE CONSTRAINT TRIGGER unit_commit AFTER INSERT OR DELETE OR UPDATE ON " +
			table + " DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN ((COALESCE(current_setting('" + UnitQueuedSetting +
			"'::text, true), ''::text) <> set_config('" + UnitQueuedSetting + "'::text, 'on'::text, true))) EXECUTE FUNCTION kernel.unit_commit()"})
	}
	return append(out,
		WallTrigger{Name: "unit_written_delete", Definition: mark("DELETE", " REFERENCING OLD TABLE AS written")},
		WallTrigger{Name: "unit_written_insert", Definition: mark("INSERT", " REFERENCING NEW TABLE AS written")},
		WallTrigger{Name: "unit_written_truncate", Definition: mark("TRUNCATE", "")},
		WallTrigger{Name: "unit_written_update", Definition: mark("UPDATE", " REFERENCING NEW TABLE AS written")},
	)
}

// RecordMark is the one trigger of the ledger's table that marks a transaction that recorded an entry, as the database prints it.
const RecordMark = "CREATE TRIGGER unit_recorded AFTER INSERT ON kernel.record_entries REFERENCING NEW TABLE AS recorded " +
	"FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_recorded()"

// UnitFunctions are the bodies of the functions of the mark and of the check at commit, by name, as the kernel's migration that
// made them last wrote them: the start-up check compares the database's with them, so a function replaced in place is seen.
func UnitFunctions() (map[string]string, error) {
	text, err := fs.ReadFile(kernelMigrations, unitMigration)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for name, tag := range map[string]string{"unit_written": "$written$", "unit_recorded": "$recorded$", "unit_commit": "$commit$"} {
		_, rest, ok := strings.Cut(string(text), "AS "+tag)
		body, _, closed := strings.Cut(rest, tag)
		if !ok || !closed {
			return nil, fmt.Errorf("%w: the body of kernel.%s", ErrUnitFunction, name)
		}
		out[name] = body
	}
	return out, nil
}

// unitMigration is the migration that last wrote the functions of the mark and of the check at commit.
const unitMigration = "migrations/0023_unit_commit.sql"

// ErrUnitFunction means the kernel's own migration lacks the body of a function of the mark or of the check at commit.
var ErrUnitFunction = errors.New("data: a function of the check at commit is missing from its migration")
