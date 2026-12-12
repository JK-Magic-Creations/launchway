package migcheck

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// CheckClassification reads the declarations of every table and column in the migrations, without a database, and holds the
// final state to the rules of docs/classification.md: everything has exactly one class, a secret or personal value is never in the
// clear, a sealed column has the type, the name and the CHECK that make it one, nothing sealed is indexed, and a key is never data
// about a person.
func CheckClassification(files []data.Migration, rules Rules) []Finding {
	m := BuildModel(files)
	out := slices.Clone(m.findings)
	for _, t := range m.Tables {
		out = append(out, checkTable(t, rules)...)
	}
	out = append(out, m.checkReferences()...)
	return out
}

func checkTable(t *TableInfo, rules Rules) []Finding {
	var out []Finding
	add := func(rule, format string, args ...any) {
		out = append(out, Finding{Rule: rule, Where: t.where, Message: fmt.Sprintf(format, args...)})
	}
	strictest := Class("")
	for _, c := range t.Columns {
		if c.broken {
			continue
		}
		if !c.Declared {
			add(RuleClassMissing, "the column %s.%s has no class: every column says what it holds with COMMENT ON COLUMN %s.%s IS 'class=...'", t.Key(), c.Name, t.Key(), c.Name)
			continue
		}
		out = append(out, checkColumn(t, c, rules)...)
		if c.Decl.Class.rank() > strictest.rank() {
			strictest = c.Decl.Class
		}
	}
	switch {
	case t.broken:
	case !t.Declared:
		add(RuleClassMissing, "the table %s has no class: say what it holds with COMMENT ON TABLE %s IS 'class=...; about=...'", t.Key(), t.Key())
	case t.Decl.About == "":
		add(RuleClassAttributes, "the table %s has no about=: a line that says what the table is for", t.Key())
	case strictest != "" && t.Decl.Class != strictest:
		add(RuleClassTable, "the table %s is class %s but its strictest column is class %s: a table has the class of the strictest thing in it", t.Key(), t.Decl.Class, strictest)
	}
	return out
}

func checkColumn(t *TableInfo, c *ColumnInfo, rules Rules) []Finding {
	var out []Finding
	where := t.where
	if c.where != "" {
		where = c.where
	}
	add := func(rule, format string, args ...any) {
		out = append(out, Finding{Rule: rule, Where: where, Message: fmt.Sprintf("%s.%s: %s", t.Key(), c.Name, fmt.Sprintf(format, args...))})
	}
	d := c.Decl
	out = append(out, checkAttributes(t, c, where)...)
	// The name says what a column is, in both directions: a column named *_sealed is sealed, and a sealed column is named so.
	for _, e := range []Enc{EncSealed, EncBlind, EncWrapped} {
		if strings.HasSuffix(c.Name, e.suffix()) && d.Enc != e {
			add(RuleSealedType, "the name ends in %s, which only a column with enc=%s may: the name is how queries and generated code recognise it", e.suffix(), e)
		}
	}
	if d.Class.sensitive() {
		if !slices.Contains(d.Class.allowed(), d.Enc) {
			add(RuleEncryptionRequired, "class %s is never stored in the clear: it needs enc= one of %v (a sealed column, a blind index, a reference with no value%s)", d.Class, d.Class.allowed(), blobHint(d.Class))
			return out
		}
	} else if d.Enc != "" {
		add(RuleClassAttributes, "class %s is held in the clear: it takes no enc=", d.Class)
		return out
	}
	if d.Enc != "" && !strings.HasSuffix(c.Name, d.Enc.suffix()) {
		add(shapeRule(d.Enc), "enc=%s needs a column whose name ends in %s", d.Enc, d.Enc.suffix())
	}
	out = append(out, checkShape(t, c, where, rules)...)
	return out
}

func blobHint(c Class) string {
	if c == ClassCustomerContent {
		return ", or an object in a store of quality/stores.json"
	}
	return ""
}

func shapeRule(e Enc) string {
	switch e {
	case EncSealed, EncWrapped:
		return RuleSealedType
	case EncBlind:
		return RuleBlindShape
	case EncBlob:
		return RuleBlobStore
	}
	return RuleRefType
}

// checkAttributes holds the optional parts to the classes that need or forbid them.
func checkAttributes(t *TableInfo, c *ColumnInfo, where string) []Finding {
	var out []Finding
	d := c.Decl
	add := func(format string, args ...any) {
		out = append(out, Finding{Rule: RuleClassAttributes, Where: where, Message: fmt.Sprintf("%s.%s: %s", t.Key(), c.Name, fmt.Sprintf(format, args...))})
	}
	if d.About != "" {
		add("about= is for a table; a column says purpose= and note=")
	}
	if d.Class == ClassPersonal && (d.Purpose == "" || d.Retention == "") {
		add("personal data says what it is for (purpose=) and how long it is kept (retention=, like 30d, 1y, org-lifetime or row-lifetime)")
	}
	if d.Retention != "" && !retentionText().MatchString(d.Retention) {
		add("retention=%s is none of a number and h, d or y, org-lifetime, row-lifetime", d.Retention)
	}
	if d.BlindOf != "" && d.Enc != EncBlind {
		add("blind_of= belongs to enc=blind")
	}
	if d.Store != "" && d.Enc != EncBlob {
		add("store= belongs to enc=blob")
	}
	return out
}

// checkShape holds a protected column to the type and the supporting pieces its way of protection needs.
func checkShape(t *TableInfo, c *ColumnInfo, where string, rules Rules) []Finding {
	var out []Finding
	d := c.Decl
	add := func(rule, format string, args ...any) {
		out = append(out, Finding{Rule: rule, Where: where, Message: fmt.Sprintf("%s.%s: %s", t.Key(), c.Name, fmt.Sprintf(format, args...))})
	}
	switch d.Enc {
	case EncSealed:
		if c.Type != "bytea" || c.IsArray {
			add(RuleSealedType, "a sealed column is bytea, and this is %s", c.Type)
		}
		switch {
		case c.envelopeNotValid:
			add(RuleSealedType, "the CHECK on the shape of a sealed value is NOT VALID and never validated: the database does not hold the rows written before it to the shape; VALIDATE CONSTRAINT it in a later file")
		case !c.Envelope:
			add(RuleSealedType, "a sealed column carries CHECK (octet_length(%s) >= %d AND get_byte(%s, 0) = %d), so that the database refuses bytes that are not an envelope", c.Name, crypt.MinSealedBytes, c.Name, crypt.FormatVersion)
		}
	case EncWrapped:
		if c.Type != "bytea" || c.IsArray {
			add(RuleSealedType, "a wrapped key is bytea, and this is %s", c.Type)
		}
		if !rules.wrappedKeyTable(t.Key()) {
			add(RuleWrappedTable, "enc=wrapped is for the tables that keep wrapped keys, listed in quality/rules.json (wrapped_key_tables) with the reason")
		}
	case EncBlind:
		out = append(out, checkBlind(t, c, where)...)
	case EncRef:
		if c.Type != "uuid" || c.IsArray {
			add(RuleRefType, "a reference is a uuid (the id of what is kept elsewhere, never the thing, and never a name a person gave it), and this is %s", c.Type)
		}
	case EncBlob:
		out = append(out, checkBlob(t, c, where, rules)...)
	}
	return out
}

func checkBlind(t *TableInfo, c *ColumnInfo, where string) []Finding {
	var out []Finding
	add := func(format string, args ...any) {
		out = append(out, Finding{Rule: RuleBlindShape, Where: where, Message: fmt.Sprintf("%s.%s: %s", t.Key(), c.Name, fmt.Sprintf(format, args...))})
	}
	if c.Type != "bytea" || c.IsArray {
		add("a blind index is bytea, and this is %s", c.Type)
	}
	src := t.Column(c.Decl.BlindOf)
	switch {
	case c.Decl.BlindOf == "":
		add("a blind index says which sealed column it indexes: blind_of=<column>")
	case src == nil || !src.Declared || src.Decl.Enc != EncSealed:
		add("blind_of=%s is not a sealed column of this table", c.Decl.BlindOf)
	case src.Decl.Class != c.Decl.Class:
		add("a blind index is the class of the column it indexes (%s), not %s", src.Decl.Class, c.Decl.Class)
	}
	return out
}

func checkBlob(t *TableInfo, c *ColumnInfo, where string, rules Rules) []Finding {
	var out []Finding
	add := func(format string, args ...any) {
		out = append(out, Finding{Rule: RuleBlobStore, Where: where, Message: fmt.Sprintf("%s.%s: %s", t.Key(), c.Name, fmt.Sprintf(format, args...))})
	}
	if c.Type != "text" || c.IsArray {
		add("the key of a stored object is text, and this is %s", c.Type)
	}
	kind, ok := rules.storeKind(c.Decl.Store)
	switch {
	case c.Decl.Store == "":
		add("an object says which kind of store holds it: store=<kind>, registered in quality/stores.json")
	case !ok:
		add("store=%s is not registered in quality/stores.json: a store declares its class and its encryption there first", c.Decl.Store)
	case kind.Encryption == StoreNotEncrypted:
		add("store=%s declares no encryption: it may hold only public and operational objects", kind.Name)
	case kind.Class.rank() < c.Decl.Class.rank():
		add("store=%s is declared for class %s, and this column is class %s", kind.Name, kind.Class, c.Decl.Class)
	}
	return out
}

// checkReferences judges every key, index and CHECK once all the declarations are known.
func (m *Model) checkReferences() []Finding {
	var out []Finding
	for _, r := range m.refs {
		if t := m.byKey[r.table]; t != nil {
			out = append(out, referenceProblems(t, r)...)
		}
	}
	for _, t := range m.Tables {
		for _, c := range t.Columns {
			if !c.Declared || c.Decl.Class.sensitive() {
				continue
			}
			if word := derivedWord(c.Name); word != "" {
				out = append(out, Finding{Rule: RuleOperationalDerived, Where: c.where, Message: fmt.Sprintf("%s.%s is class %s but its name says %q: a value derived from protected data is as protected as the data (declare it with the class of its source, sealed)", t.Key(), c.Name, c.Decl.Class, word)})
			}
		}
	}
	return out
}

// referenceProblems judges one key, index or CHECK of a table.
func referenceProblems(t *TableInfo, r reference) []Finding {
	var out []Finding
	sensitiveSeen, clearSeen := false, false
	for _, name := range r.cols {
		col := t.Column(name)
		if col == nil || !col.Declared {
			continue
		}
		if r.kind == "check" {
			sensitiveSeen = sensitiveSeen || col.Decl.Class.sensitive()
			clearSeen = clearSeen || (!col.Decl.Class.sensitive() && !isStructural(name))
			continue
		}
		out = append(out, indexedColumnProblems(t, name, col.Decl, r)...)
	}
	if r.kind == "check" && sensitiveSeen && clearSeen {
		out = append(out, Finding{Rule: RuleOperationalDerived, Where: r.where, Message: fmt.Sprintf("a CHECK of %s relates a column in the clear to a sensitive one (%s): a rule between them makes the clear one a function of the protected one", t.Key(), strings.Join(r.cols, ", "))})
	}
	return out
}

// indexedColumnProblems judges a column that is part of a key or an index.
func indexedColumnProblems(t *TableInfo, name string, d Declaration, r reference) []Finding {
	var out []Finding
	if d.Enc == EncSealed || d.Enc == EncWrapped {
		out = append(out, Finding{Rule: RuleSealedIndex, Where: r.where, Message: fmt.Sprintf("%s.%s is sealed: a %s on a value that is different every time it is sealed finds nothing, and one over the ciphertext shows its order; index a blind index (enc=blind) to look up by equality", t.Key(), name, r.kind)})
	}
	if (r.kind == "primary key" || r.kind == "foreign key") && d.Class.sensitive() {
		out = append(out, Finding{Rule: RuleKeyClass, Where: r.where, Message: fmt.Sprintf("%s.%s is class %s and is in a %s: a key travels into every index, log and plan, so it is never personal, secret or customer data", t.Key(), name, d.Class, r.kind)})
	}
	return out
}

// isStructural says a column is bookkeeping that a CHECK may relate to anything (a state, a version, a time).
func isStructural(name string) bool { return name == "org_id" || name == "id" }

// derivedWords are the words in the name of a column that say it holds a piece or an image of other data: a column of class
// operational or public does not.
func derivedWord(name string) string {
	for _, part := range strings.Split(name, "_") {
		switch part {
		case "hash", "digest", "fingerprint", "last4", "masked", "initials", "prefix", "suffix", "excerpt", "snippet", "preview", "redacted":
			return part
		}
	}
	return ""
}
