package migcheck

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// ColumnInfo is one column as the migrations leave it, with its declaration.
type ColumnInfo struct {
	Name     string
	Type     string
	IsArray  bool
	Decl     Declaration
	Declared bool
	// broken says a comment was written but is not a declaration: the grammar rule has said so, and nothing more is said of it.
	broken bool
	// Envelope says a CHECK on the column holds the shape of a sealed value (the version byte and the minimum length).
	Envelope bool
	// envelopeBy is the name of the constraint that holds the envelope shape: dropping or renaming it is followed.
	envelopeBy string
	where      string
}

// TableInfo is one table as the migrations leave it. A partition has no columns of its own and is not listed: it is the parent's.
type TableInfo struct {
	Schema   string
	Name     string
	Decl     Declaration
	Declared bool
	broken   bool
	Columns  []*ColumnInfo
	where    string
}

// Key is schema.table.
func (t *TableInfo) Key() string { return t.Schema + "." + t.Name }

// Column finds a column by name.
func (t *TableInfo) Column(name string) *ColumnInfo {
	for _, c := range t.Columns {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// reference is a use of columns by a key, an index or a CHECK, judged once every declaration is known.
type reference struct {
	where string
	table string
	kind  string // "primary key", "foreign key", "unique constraint", "index", "check"
	cols  []string
	name  string // the name of a constraint, as the database names it when the migration does not
}

// Model is what the migrations of the sources, read in order, leave behind: the tables and columns, what each declares, and which
// keys, indexes and CHECKs name which columns. It is built from the files alone, without a database.
type Model struct {
	Tables   []*TableInfo
	byKey    map[string]*TableInfo
	refs     []reference
	findings []Finding
}

// Table finds a table by schema.table.
func (m *Model) Table(key string) *TableInfo { return m.byKey[key] }

func (m *Model) add(rule, where, format string, args ...any) {
	m.findings = append(m.findings, Finding{Rule: rule, Where: where, Message: fmt.Sprintf(format, args...)})
}

// BuildModel reads the files in the order the runner applies them. The findings are the ones about the files themselves (a
// comment that does not parse, a class declared twice or changed to a weaker one); the rules about the final state are in
// CheckClassification.
func BuildModel(files []data.Migration) *Model {
	m := &Model{byKey: map[string]*TableInfo{}}
	for _, f := range files {
		tree, err := pg.Parse(f.SQL)
		if err != nil {
			continue // the statement rules report a file that is not PostgreSQL
		}
		w := &walker{m: m, file: f, seen: map[string]bool{}}
		for _, raw := range tree.Stmts {
			w.statement(raw)
		}
	}
	for _, t := range m.byKey {
		m.Tables = append(m.Tables, t)
	}
	sort.Slice(m.Tables, func(i, j int) bool { return m.Tables[i].Key() < m.Tables[j].Key() })
	return m
}

// walker reads one file.
type walker struct {
	m    *Model
	file data.Migration
	seen map[string]bool // objects commented in this file
}

func (w *walker) where(raw *pg.RawStmt) string {
	return fmt.Sprintf("%s/%s:%d", w.file.Source, w.file.File(), lineOf(w.file.SQL, int(raw.StmtLocation)))
}

func (w *walker) statement(raw *pg.RawStmt) {
	switch n := raw.Stmt.Node.(type) {
	case *pg.Node_CreateStmt:
		w.create(raw, n.CreateStmt)
	case *pg.Node_AlterTableStmt:
		w.alter(raw, n.AlterTableStmt)
	case *pg.Node_IndexStmt:
		w.index(raw, n.IndexStmt)
	case *pg.Node_CommentStmt:
		w.comment(raw, n.CommentStmt)
	case *pg.Node_RenameStmt:
		w.rename(n.RenameStmt)
	}
}

func relKey(r *pg.RangeVar) string {
	if r == nil {
		return ""
	}
	return r.Schemaname + "." + r.Relname
}

func (w *walker) create(raw *pg.RawStmt, s *pg.CreateStmt) {
	if s.Partbound != nil {
		return // a partition is the parent's table: it has the parent's columns and the parent's declarations
	}
	t := &TableInfo{Schema: s.Relation.Schemaname, Name: s.Relation.Relname, where: w.where(raw)}
	w.m.byKey[t.Key()] = t
	for _, elt := range s.TableElts {
		switch e := elt.Node.(type) {
		case *pg.Node_ColumnDef:
			w.addColumn(raw, t, e.ColumnDef)
		case *pg.Node_Constraint:
			w.constraint(raw, t, e.Constraint, nil)
		}
	}
}

func (w *walker) addColumn(raw *pg.RawStmt, t *TableInfo, def *pg.ColumnDef) {
	col := &ColumnInfo{Name: def.Colname, where: w.where(raw)}
	if def.TypeName != nil && len(def.TypeName.Names) > 0 {
		col.Type = def.TypeName.Names[len(def.TypeName.Names)-1].GetString_().GetSval()
		col.IsArray = len(def.TypeName.ArrayBounds) > 0
	}
	t.Columns = append(t.Columns, col)
	for _, c := range def.Constraints {
		if cc := c.GetConstraint(); cc != nil {
			w.constraint(raw, t, cc, []string{def.Colname})
		}
	}
}

func (w *walker) constraint(raw *pg.RawStmt, t *TableInfo, c *pg.Constraint, implicit []string) {
	cols := stringsOf(c.Keys)
	if len(cols) == 0 {
		cols = implicit
	}
	switch c.Contype {
	case pg.ConstrType_CONSTR_PRIMARY:
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "primary key", cols, w.constraintName(t, c, cols)})
	case pg.ConstrType_CONSTR_UNIQUE:
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "unique constraint", cols, w.constraintName(t, c, cols)})
	case pg.ConstrType_CONSTR_FOREIGN:
		fk := stringsOf(c.FkAttrs)
		if len(fk) == 0 {
			fk = implicit
		}
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "foreign key", fk, w.constraintName(t, c, fk)})
	case pg.ConstrType_CONSTR_CHECK:
		refs := columnsIn(c.RawExpr)
		constraintName := w.constraintName(t, c, refs)
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "check", valuesIn(c.RawExpr), constraintName})
		for _, name := range refs {
			if col := t.Column(name); col != nil && envelopeCheck(c.RawExpr, name) {
				col.Envelope, col.envelopeBy = true, constraintName
			}
		}
	}
}

// constraintName is the name of a constraint: the one the migration gave it, or the one PostgreSQL gives (the table, the first column and
// a suffix), which is what a later ALTER TABLE names.
func (*walker) constraintName(t *TableInfo, c *pg.Constraint, cols []string) string {
	if c.Conname != "" {
		return c.Conname
	}
	suffix := map[pg.ConstrType]string{pg.ConstrType_CONSTR_PRIMARY: "pkey", pg.ConstrType_CONSTR_UNIQUE: "key", pg.ConstrType_CONSTR_FOREIGN: "fkey", pg.ConstrType_CONSTR_CHECK: "check"}[c.Contype]
	if len(cols) == 0 {
		return t.Name + "_" + suffix
	}
	return t.Name + "_" + cols[0] + "_" + suffix
}

func stringsOf(nodes []*pg.Node) []string {
	var out []string
	for _, n := range nodes {
		if s := n.GetString_(); s != nil {
			out = append(out, s.Sval)
		}
	}
	return out
}

// columnsIn lists the column names an expression names, once each. A name qualified with a table is read as the column.
func columnsIn(expr *pg.Node) []string {
	if expr == nil {
		return nil
	}
	var out []string
	visit(expr.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		ref, ok := m.(*pg.ColumnRef)
		if !ok || len(ref.Fields) == 0 {
			return
		}
		if name := ref.Fields[len(ref.Fields)-1].GetString_().GetSval(); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	})
	return out
}

// valuesIn is columnsIn without the columns that are only asked whether they are NULL or how long they are: a rule about the shape of
// a column says nothing about its value.
func valuesIn(expr *pg.Node) []string {
	if expr == nil {
		return nil
	}
	shape := map[*pg.ColumnRef]bool{}
	visit(expr.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.NullTest:
			if ref := n.Arg.GetColumnRef(); ref != nil {
				shape[ref] = true
			}
		case *pg.FuncCall:
			if name, _ := callName(n); (name == "octet_length" || name == "get_byte") && len(n.Args) > 0 {
				if ref := n.Args[0].GetColumnRef(); ref != nil {
					shape[ref] = true
				}
			}
		}
	})
	var out []string
	visit(expr.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		ref, ok := m.(*pg.ColumnRef)
		if !ok || shape[ref] || len(ref.Fields) == 0 {
			return
		}
		if name := ref.Fields[len(ref.Fields)-1].GetString_().GetSval(); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	})
	return out
}

func (w *walker) alter(raw *pg.RawStmt, s *pg.AlterTableStmt) {
	t := w.m.byKey[relKey(s.Relation)]
	if t == nil {
		return
	}
	for _, c := range s.Cmds {
		cmd := c.GetAlterTableCmd()
		switch cmd.GetSubtype() {
		case pg.AlterTableType_AT_AddColumn:
			if def := cmd.Def.GetColumnDef(); def != nil {
				w.addColumn(raw, t, def)
			}
		case pg.AlterTableType_AT_DropColumn:
			t.Columns = slices.DeleteFunc(t.Columns, func(c *ColumnInfo) bool { return c.Name == cmd.Name })
			w.m.refs = slices.DeleteFunc(w.m.refs, func(r reference) bool { return r.table == t.Key() && slices.Contains(r.cols, cmd.Name) })
		case pg.AlterTableType_AT_AddConstraint:
			if con := cmd.Def.GetConstraint(); con != nil {
				w.constraint(raw, t, con, nil)
			}
		case pg.AlterTableType_AT_DropConstraint:
			w.dropConstraint(t, cmd.Name)
		case pg.AlterTableType_AT_AlterColumnType:
			if col := t.Column(cmd.Name); col != nil {
				if def := cmd.Def.GetColumnDef(); def != nil && def.TypeName != nil && len(def.TypeName.Names) > 0 {
					col.Type = def.TypeName.Names[len(def.TypeName.Names)-1].GetString_().GetSval()
					col.IsArray = len(def.TypeName.ArrayBounds) > 0
				}
			}
		}
	}
}

func (w *walker) index(raw *pg.RawStmt, s *pg.IndexStmt) {
	var cols []string
	add := func(name string) {
		if name != "" && !slices.Contains(cols, name) {
			cols = append(cols, name)
		}
	}
	for _, list := range [][]*pg.Node{s.IndexParams, s.IndexIncludingParams} {
		for _, p := range list {
			el := p.GetIndexElem()
			add(el.GetName())
			for _, name := range columnsIn(el.GetExpr()) {
				add(name)
			}
		}
	}
	for _, name := range columnsIn(s.WhereClause) {
		add(name)
	}
	w.m.refs = append(w.m.refs, reference{w.where(raw), relKey(s.Relation), "index", cols, ""})
}

// dropConstraint forgets a constraint: a key or CHECK that is gone no longer holds anything, and a column whose envelope CHECK it was no
// longer has one.
func (w *walker) dropConstraint(t *TableInfo, name string) {
	w.m.refs = slices.DeleteFunc(w.m.refs, func(r reference) bool { return r.table == t.Key() && r.name == name && name != "" })
	for _, c := range t.Columns {
		if c.envelopeBy == name {
			c.Envelope, c.envelopeBy = false, ""
		}
	}
}

func (w *walker) rename(s *pg.RenameStmt) {
	t := w.m.byKey[relKey(s.Relation)]
	switch {
	case t == nil:
	case s.RenameType == pg.ObjectType_OBJECT_COLUMN:
		w.renameColumn(t, s)
	case s.RenameType == pg.ObjectType_OBJECT_TABCONSTRAINT:
		w.renameConstraint(t, s)
	case s.RenameType == pg.ObjectType_OBJECT_TABLE:
		w.renameTable(t, s)
	}
}

// renameColumn renames a column and the places that name it.
func (w *walker) renameColumn(t *TableInfo, s *pg.RenameStmt) {
	if c := t.Column(s.Subname); c != nil {
		c.Name = s.Newname
	}
	for i, r := range w.m.refs {
		if r.table != t.Key() {
			continue
		}
		w.m.refs[i].cols = slices.Clone(r.cols)
		for j, name := range r.cols {
			if name == s.Subname {
				w.m.refs[i].cols[j] = s.Newname
			}
		}
	}
}

// renameConstraint renames a constraint and the envelope CHECK a column holds by that name.
func (w *walker) renameConstraint(t *TableInfo, s *pg.RenameStmt) {
	for i, r := range w.m.refs {
		if r.table == t.Key() && r.name == s.Subname {
			w.m.refs[i].name = s.Newname
		}
	}
	for _, c := range t.Columns {
		if c.envelopeBy == s.Subname {
			c.envelopeBy = s.Newname
		}
	}
}

// renameTable renames a table and the places that name it.
func (w *walker) renameTable(t *TableInfo, s *pg.RenameStmt) {
	delete(w.m.byKey, t.Key())
	old := t.Key()
	t.Name = s.Newname
	w.m.byKey[t.Key()] = t
	for i, r := range w.m.refs {
		if r.table == old {
			w.m.refs[i].table = t.Key()
		}
	}
}

// comment applies a declaration. A second declaration of the same object in one file is refused; one in a later file changes the
// class, and the change must be to a stricter one, or say that the data was encrypted again (reencrypt=).
func (w *walker) comment(raw *pg.RawStmt, s *pg.CommentStmt) {
	if s.Objtype != pg.ObjectType_OBJECT_TABLE && s.Objtype != pg.ObjectType_OBJECT_COLUMN {
		return
	}
	names := stringsOf(s.Object.GetList().GetItems())
	where := w.where(raw)
	need := 2
	if s.Objtype == pg.ObjectType_OBJECT_COLUMN {
		need = 3
	}
	if len(names) != need {
		return // the statement rules refuse the name
	}
	t := w.m.byKey[names[0]+"."+names[1]]
	if t == nil {
		w.m.add(RuleClassTarget, where, "%s is commented here but no migration has made it", strings.Join(names, "."))
		return
	}
	key := strings.Join(names, ".")
	decl, err := ParseDeclaration(s.Comment)
	if err != nil {
		w.m.add(RuleClassGrammar, where, "the comment on %s is not a declaration: %v", key, err)
		markBroken(t, names)
		return
	}
	if w.seen[key] {
		w.m.add(RuleClassDuplicate, where, "%s is declared twice in this file: an object has exactly one class", key)
		return
	}
	w.seen[key] = true
	if need == 2 {
		w.applyTable(where, t, decl)
		return
	}
	col := t.Column(names[2])
	if col == nil {
		w.m.add(RuleClassTarget, where, "%s is commented here but is not a column of the table", key)
		return
	}
	w.applyColumn(where, key, col, decl)
}

// markBroken notes that the declaration of the object is unreadable, so that it is not also reported as missing.
func markBroken(t *TableInfo, names []string) {
	if len(names) == 2 {
		t.broken = true
	} else if c := t.Column(names[2]); c != nil {
		c.broken = true
	}
}

func (w *walker) applyTable(where string, t *TableInfo, d Declaration) {
	if t.Declared {
		w.change(where, t.Key(), t.Decl, d)
	} else if d.Reencrypt != "" {
		w.m.add(RuleClassChange, where, "%s says reencrypt= but has not been declared before", t.Key())
	}
	t.Decl, t.Declared = d, true
}

func (w *walker) applyColumn(where, key string, c *ColumnInfo, d Declaration) {
	if c.Declared {
		w.change(where, key, c.Decl, d)
	} else if d.Reencrypt != "" {
		w.m.add(RuleClassChange, where, "%s says reencrypt= but has not been declared before", key)
	}
	c.Decl, c.Declared = d, true
}

// change judges a later declaration of an object that has one: stricter is allowed; weaker, or another way of protecting it, only
// with reencrypt= to say that what is stored was encrypted again or moved.
func (w *walker) change(where, key string, old, now Declaration) {
	weaker := now.Class.rank() < old.Class.rank()
	moved := now.Enc != old.Enc
	if (weaker || moved) && now.Reencrypt == "" {
		w.m.add(RuleClassChange, where, "%s changes from class %s (%s) to class %s (%s): a class may only become stricter, unless the comment says reencrypt= and what is done to the stored values", key, old.Class, orClear(old.Enc), now.Class, orClear(now.Enc))
	}
}

func orClear(e Enc) string {
	if e == "" {
		return "clear"
	}
	return string(e)
}

// envelopeCheck says expr is `octet_length(col) >= 62 AND get_byte(col, 0) = 1`, the shape every sealed column carries so that the
// database itself refuses bytes that are not an envelope of this version.
func envelopeCheck(expr *pg.Node, col string) bool {
	b := expr.GetBoolExpr()
	if b == nil || b.Boolop != pg.BoolExprType_AND_EXPR || len(b.Args) != 2 {
		return false
	}
	return (isLengthCheck(b.Args[0], col) && isVersionCheck(b.Args[1], col)) || (isLengthCheck(b.Args[1], col) && isVersionCheck(b.Args[0], col))
}

func opOf(n *pg.Node, op string) *pg.A_Expr {
	a := n.GetAExpr()
	if a == nil || a.Kind != pg.A_Expr_Kind_AEXPR_OP || len(a.Name) != 1 || a.Name[0].GetString_().GetSval() != op {
		return nil
	}
	return a
}

func isColumn(n *pg.Node, col string) bool {
	ref := n.GetColumnRef()
	return ref != nil && len(ref.Fields) == 1 && ref.Fields[0].GetString_().GetSval() == col
}

func callOf(n *pg.Node, name string, args int) *pg.FuncCall {
	c := n.GetFuncCall()
	if c == nil || len(c.Funcname) != 1 || c.Funcname[0].GetString_().GetSval() != name || len(c.Args) != args {
		return nil
	}
	return c
}

func isInt(n *pg.Node, want int32) bool {
	v, ok := n.GetAConst().GetVal().(*pg.A_Const_Ival)
	return ok && v.Ival.GetIval() == want
}

func isLengthCheck(n *pg.Node, col string) bool {
	a := opOf(n, ">=")
	if a == nil {
		return false
	}
	call := callOf(a.Lexpr, "octet_length", 1)
	return call != nil && isColumn(call.Args[0], col) && isInt(a.Rexpr, crypt.MinSealedBytes)
}

func isVersionCheck(n *pg.Node, col string) bool {
	a := opOf(n, "=")
	if a == nil {
		return false
	}
	call := callOf(a.Lexpr, "get_byte", 2)
	return call != nil && isColumn(call.Args[0], col) && isInt(call.Args[1], 0) && isInt(a.Rexpr, crypt.FormatVersion)
}
