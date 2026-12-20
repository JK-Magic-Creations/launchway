package inventory

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// The levels of the inventory: a Product groups Projects, and a Project holds components.
const (
	LevelProduct   = "product"
	LevelProject   = "project"
	LevelComponent = "component"
)

// Levels are the levels in the order screens show them.
func Levels() []string { return []string{LevelProduct, LevelProject, LevelComponent} }

// LevelName is what an Organization calls a level: one record of it, and many.
type LevelName struct {
	Level    string
	Singular string
	Plural   string
	// Default says the Organization gave the level no names of its own.
	Default bool
}

func defaultLevelName(level string) LevelName {
	switch level {
	case LevelProduct:
		return LevelName{Level: level, Singular: "Product", Plural: "Products", Default: true}
	case LevelProject:
		return LevelName{Level: level, Singular: "Project", Plural: "Projects", Default: true}
	}
	return LevelName{Level: LevelComponent, Singular: "Component", Plural: "Components", Default: true}
}

// LevelNames returns the names of the three levels in the Organization's words, the defaults where it gave none.
func (*Records) LevelNames(ctx context.Context, u *work.Unit) ([]LevelName, error) {
	rows, err := inventorydb.New(u.Tx()).ListLevelNames(ctx, u.Organization())
	if err != nil {
		return nil, err
	}
	given := map[string]LevelName{}
	for _, row := range rows {
		given[row.Level] = LevelName{Level: row.Level, Singular: row.Singular, Plural: row.Plural}
	}
	out := make([]LevelName, 0, len(Levels()))
	for _, level := range Levels() {
		if n, ok := given[level]; ok {
			out = append(out, n)
		} else {
			out = append(out, defaultLevelName(level))
		}
	}
	return out, nil
}

// SetLevelNames gives levels names of the Organization's own. A level whose two names are empty goes back to its defaults; a level
// not named stays as it is. The entry names the levels, never the words.
func (r *Records) SetLevelNames(ctx context.Context, u *work.Unit, names []LevelName) ([]LevelName, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	var changed []string
	seen := map[string]bool{}
	for _, n := range names {
		if !slices.Contains(Levels(), n.Level) || seen[n.Level] {
			return nil, refuse(ErrInvalid, "the level is product, project or component, each once")
		}
		seen[n.Level] = true
		if n.Singular == "" && n.Plural == "" {
			if _, err := q.ClearLevelName(ctx, inventorydb.ClearLevelNameParams{OrgID: org, Level: n.Level}); err != nil {
				return nil, err
			}
		} else {
			if err := checkLevelWord("singular name", n.Singular); err != nil {
				return nil, err
			}
			if err := checkLevelWord("plural name", n.Plural); err != nil {
				return nil, err
			}
			id, err := uuid.NewV7()
			if err != nil {
				return nil, err
			}
			if _, err = q.SetLevelName(ctx, inventorydb.SetLevelNameParams{OrgID: org, ID: id, Level: n.Level, Singular: n.Singular, Plural: n.Plural}); err != nil {
				return nil, err
			}
		}
		changed = append(changed, n.Level)
	}
	if len(changed) > 0 {
		if err := u.Record(ctx, entry.Entry{Kind: KindLevelNamesChanged, Target: levelTarget(org), Facts: map[string]any{"levels": strings.Join(changed, ",")}}); err != nil {
			return nil, err
		}
	}
	return r.LevelNames(ctx, u)
}

func checkLevelWord(what, s string) error {
	if s == "" || s != strings.TrimSpace(s) {
		return refuse(ErrInvalid, "the %s is not empty and has no space at either end", what)
	}
	return checkLength(what, s, levelWordBound)
}
