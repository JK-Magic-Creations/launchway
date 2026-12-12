package migcheck

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/migcheck/internal/catq"
)

// CheckClassificationCatalogue compares what the migrated database holds of the classification with what the files declare: the
// comment on every table and column, and the envelope CHECK of every sealed column. The rules on the files read text; this one
// reads the database the files made, so a migration that does something the reader of the text did not foresee is found here.
func CheckClassificationCatalogue(ctx context.Context, db catq.DBTX, model *Model) ([]Finding, error) {
	rows, err := catq.New(db).ListComments(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the comments: %w", err)
	}
	cat, err := loadCatalogue(ctx, db)
	if err != nil {
		return nil, err
	}
	comments := map[string]string{}
	for _, r := range rows {
		key := r.SchemaName + "." + r.TableName
		if r.ColumnName != "" {
			key += "." + r.ColumnName
		}
		comments[key] = r.Comment
	}
	return compareClassification(model, comments, cat), nil
}

// compareClassification is the comparison, on what was read: the comments by "schema.table" and "schema.table.column".
func compareClassification(model *Model, comments map[string]string, cat catalogue) []Finding {
	var out []Finding
	add := func(where, format string, args ...any) {
		out = append(out, Finding{Rule: RuleClassCatalogue, Where: where, Message: fmt.Sprintf(format, args...)})
	}
	declared := map[string]bool{}
	for _, t := range model.Tables {
		declared[t.Key()] = true
		checkComment(t.Key(), t.Decl, t.Declared, comments, add)
		for _, c := range t.Columns {
			key := t.Key() + "." + c.Name
			declared[key] = true
			checkComment(key, c.Decl, c.Declared, comments, add)
			if c.Declared && c.Decl.Enc == EncSealed {
				checkEnvelope(cat, t, c, add)
			}
		}
	}
	for key := range comments {
		if !declared[key] {
			add(key, "the database has a comment here and the files make nothing of this name")
		}
	}
	slices.SortFunc(out, func(a, b Finding) int { return strings.Compare(a.Where+a.Message, b.Where+b.Message) })
	return out
}

func checkComment(key string, want Declaration, declared bool, comments map[string]string, add func(string, string, ...any)) {
	text, has := comments[key]
	switch {
	case !declared && !has:
	case declared && !has:
		add(key, "the files declare a classification and the database holds no comment")
	case !declared:
		add(key, "the database holds a comment and the files declare none")
	default:
		got, err := ParseDeclaration(text)
		if err != nil || got != want {
			add(key, "the comment in the database is not the declaration in the files")
		}
	}
}

// checkEnvelope finds the CHECK that holds the shape of a sealed value on a column of the migrated database.
func checkEnvelope(cat catalogue, t *TableInfo, c *ColumnInfo, add func(string, string, ...any)) {
	for _, tb := range cat {
		if tb.key() != t.Key() {
			continue
		}
		col, ok := tb.col(c.Name)
		if !ok || col.dataType != "bytea" {
			add(t.Key()+"."+c.Name, "a sealed column is bytea in the database, and this one is %q", col.dataType)
			return
		}
		for _, k := range tb.constraints {
			if k.kind == "c" && strings.Contains(k.definition, "octet_length("+c.Name+") >= 62") && strings.Contains(k.definition, "get_byte("+c.Name+", 0) = 1") {
				return
			}
		}
		add(t.Key()+"."+c.Name, "the database holds no CHECK for the shape of a sealed value on this column")
		return
	}
	add(t.Key()+"."+c.Name, "the table is not in the database")
}
