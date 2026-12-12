package migcheck

import (
	"fmt"
	"path/filepath"
	"strings"
)

// InventoryPath is where the generated inventory is written, relative to the root of the repository.
const InventoryPath = "docs/reference/data-inventory.md"

// Inventory is the page that lists everything the platform stores in its database, by what it holds and how it is protected. It is
// written from the declarations in the migrations and from quality/stores.json, never by hand: the generated gate fails when the
// committed page differs from this text. The migrations of the repository at root are read (the kernel's own and each module's), and
// the page is not made at all while a declaration breaks a rule.
func Inventory(root string) (text []byte, problems []Finding, err error) {
	model, files, err := loadModelFiles(root)
	if err != nil {
		return nil, nil, err
	}
	stores, err := LoadStores(filepath.Join(root, "quality", "stores.json"))
	if err != nil {
		return nil, nil, err
	}
	rules, err := LoadRules(filepath.Join(root, "quality", "rules.json"))
	if err != nil {
		return nil, nil, err
	}
	if found := CheckClassification(files, rules); len(found) > 0 {
		return nil, found, nil
	}
	return []byte(render(model, stores)), nil, nil
}

func clear0(e Enc) string {
	if e == "" {
		return "clear"
	}
	return string(e)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// codeOrDash writes a value of a fixed vocabulary (a retention such as `org-lifetime`) as code, or a dash when there is none.
func codeOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return "`" + s + "`"
}

func render(m *Model, stores []StoreKind) string {
	var b strings.Builder
	b.WriteString("---\ntitle: \"Data inventory\"\nlevel: reference\nstatus: exists\nquestion: \"Which table and column holds what class of data, and how is it protected?\"\n---\n\n# Data inventory\n\n**Question.** Which table and column holds what class of data, and how is it protected?\n\n**Up:** [Data classification](../architecture/classification/index.md)\n\n")
	b.WriteString("This page is generated from the declarations in the migrations (`make data-inventory`), and the `generated` gate fails when it differs from what they say. Do not edit it: change the `COMMENT` in the migration, as [the classification](../internals/classification/checks.md) describes. Every table and column of the kernel and of every module is here, with what it holds and how it is protected.\n\n")
	counts := map[Class]int{}
	cols := 0
	for _, t := range m.Tables {
		for _, c := range t.Columns {
			counts[c.Decl.Class]++
			cols++
		}
	}
	fmt.Fprintf(&b, "## Summary\n\n%d tables and %d columns.\n\n| Class | Columns |\n|---|---|\n", len(m.Tables), cols)
	for _, c := range Classes() {
		fmt.Fprintf(&b, "| %s | %d |\n", c, counts[c])
	}
	b.WriteString("\n## Tables\n\n| Table | Class | What it is for |\n|---|---|---|\n")
	for _, t := range m.Tables {
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", t.Key(), t.Decl.Class, t.Decl.About)
	}
	b.WriteString("\n## Columns\n\n| Table | Column | Class | Protection | Purpose | Retention | Note |\n|---|---|---|---|---|---|---|\n")
	for _, t := range m.Tables {
		for _, c := range t.Columns {
			d := c.Decl
			prot := clear0(d.Enc)
			switch d.Enc {
			case EncBlind:
				prot += " of `" + d.BlindOf + "`"
			case EncBlob:
				prot += " in store `" + d.Store + "`"
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | %s | %s | %s |\n", t.Key(), c.Name, d.Class, prot, dash(d.Purpose), codeOrDash(d.Retention), dash(d.Note))
		}
	}
	b.WriteString("\n## Stores of objects\n\n")
	if len(stores) == 0 {
		b.WriteString("No kind of store has registered in `quality/stores.json` yet.\n")
		return b.String()
	}
	b.WriteString("| Kind | Class | Encryption | Key custody | What it is for |\n|---|---|---|---|---|\n")
	for _, s := range stores {
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n", s.Name, s.Class, s.Encryption, s.KeyCustody, s.Reason)
	}
	return b.String()
}
