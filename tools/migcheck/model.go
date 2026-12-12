package migcheck

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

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
	// Envelope says a validated CHECK on the column holds the shape of a sealed value (the version byte and the minimum length).
	Envelope bool
	// envelopeNotValid says the only CHECKs that hold the shape were added NOT VALID and never validated: the database does not
	// hold the rows written before them to it.
	envelopeNotValid bool
	where            string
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
	// constraints are the table's constraints, by the names the database gives them.
	constraints []*constraintInfo
}

// constraintInfo is one constraint of a table as the database holds it after the migrations: its name, chosen as PostgreSQL chooses
// it when the migration gives none, the columns it names, and, for a CHECK that holds the shape of a sealed value, the column.
type constraintInfo struct {
	name string
	// index says the constraint is a primary key or a unique constraint: an index of the same name holds it.
	index bool
	cols  []string
	// envelope is the column whose envelope shape the CHECK holds, or empty.
	envelope string
	// valid is false for a constraint added NOT VALID and not validated since.
	valid bool
}

// ConstraintNames are the names of the table's constraints, in the order they were made.
func (t *TableInfo) ConstraintNames() []string {
	out := make([]string, 0, len(t.constraints))
	for _, k := range t.constraints {
		out = append(out, k.name)
	}
	return out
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
	// indexes holds, by schema, the names of the indexes the migrations made that hold no constraint, and the table of each: a name
	// PostgreSQL chooses for a key or an index must not be one of them.
	indexes map[string]map[string]string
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
	m := &Model{byKey: map[string]*TableInfo{}, indexes: map[string]map[string]string{}}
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
		for _, c := range t.Columns {
			for _, k := range t.constraints {
				if k.envelope == c.Name {
					c.Envelope = c.Envelope || k.valid
					c.envelopeNotValid = c.envelopeNotValid || !k.valid
				}
			}
			c.envelopeNotValid = c.envelopeNotValid && !c.Envelope
		}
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
	var pending []pendingConstraint
	for _, elt := range s.TableElts {
		switch e := elt.Node.(type) {
		case *pg.Node_ColumnDef:
			pending = append(pending, w.addColumn(raw, t, e.ColumnDef)...)
		case *pg.Node_Constraint:
			pending = append(pending, pendingConstraint{e.Constraint, nil})
		}
	}
	// PostgreSQL makes the CHECKs with the table, then the indexes of the keys, then the foreign keys, each in the order written, and
	// names each when it is made: the order decides which of two unnamed constraints gets the suffix. A CHECK made with the table
	// is valid, NOT VALID or not.
	for _, phase := range []int{passCheck, passKey, passForeign} {
		for _, p := range pending {
			if constraintPass(p.c) == phase {
				w.constraint(raw, t, p.c, p.implicit, true)
			}
		}
	}
}

// pendingConstraint is a constraint of a statement not made yet, with the column it is written on when it is a column's.
type pendingConstraint struct {
	c        *pg.Constraint
	implicit []string
}

// The passes in which PostgreSQL carries out the parts of a CREATE TABLE or an ALTER TABLE, as far as the model follows them: what
// is dropped goes first, then the change of a type, the columns added, the keys (with their indexes), the CHECKs and foreign keys,
// and the rest.
const (
	passDrop = iota
	passType
	passColumn
	passKey
	passCheck
	passForeign
	passOther
)

// constraintPass is when a constraint is made in an ALTER TABLE: keys with their indexes, then CHECKs and foreign keys together.
func constraintPass(c *pg.Constraint) int {
	switch c.Contype {
	case pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_EXCLUSION:
		return passKey
	case pg.ConstrType_CONSTR_FOREIGN:
		return passForeign
	case pg.ConstrType_CONSTR_CHECK:
		return passCheck
	}
	return passOther
}

// addColumn adds a column, and returns its constraints for the caller to make when PostgreSQL makes them.
func (w *walker) addColumn(raw *pg.RawStmt, t *TableInfo, def *pg.ColumnDef) []pendingConstraint {
	col := &ColumnInfo{Name: def.Colname, where: w.where(raw)}
	if def.TypeName != nil && len(def.TypeName.Names) > 0 {
		col.Type = def.TypeName.Names[len(def.TypeName.Names)-1].GetString_().GetSval()
		col.IsArray = len(def.TypeName.ArrayBounds) > 0
	}
	t.Columns = append(t.Columns, col)
	var out []pendingConstraint
	for _, c := range def.Constraints {
		if cc := c.GetConstraint(); cc != nil {
			out = append(out, pendingConstraint{cc, []string{def.Colname}})
		}
	}
	return out
}

// constraint makes a constraint of the table. made says it is made with the table, where a CHECK is valid even when written NOT
// VALID.
func (w *walker) constraint(raw *pg.RawStmt, t *TableInfo, c *pg.Constraint, implicit []string, made bool) {
	cols := stringsOf(c.Keys)
	if len(cols) == 0 {
		cols = implicit
	}
	valid := made || !c.SkipValidation
	switch c.Contype {
	case pg.ConstrType_CONSTR_PRIMARY:
		name := w.keyName(t, c, "", "pkey")
		t.constraints = append(t.constraints, &constraintInfo{name: name, index: true, cols: cols, valid: true})
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "primary key", cols, name})
	case pg.ConstrType_CONSTR_UNIQUE:
		name := w.keyName(t, c, nameAddition(cols), "key")
		t.constraints = append(t.constraints, &constraintInfo{name: name, index: true, cols: cols, valid: true})
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "unique constraint", cols, name})
	case pg.ConstrType_CONSTR_FOREIGN:
		fk := stringsOf(c.FkAttrs)
		if len(fk) == 0 {
			fk = implicit
		}
		name := c.Conname
		if name == "" {
			name = w.chooseConstraintName(t.Schema, t.Name, nameAddition(fk), "fkey")
		}
		t.constraints = append(t.constraints, &constraintInfo{name: name, cols: fk, valid: valid})
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "foreign key", fk, name})
	case pg.ConstrType_CONSTR_CHECK:
		refs := columnsIn(c.RawExpr)
		name := c.Conname
		if name == "" {
			// PostgreSQL names a CHECK after its column only when it names exactly one.
			column := ""
			if len(refs) == 1 {
				column = refs[0]
			}
			name = w.chooseConstraintName(t.Schema, t.Name, column, "check")
		}
		k := &constraintInfo{name: name, cols: refs, valid: valid}
		for _, col := range refs {
			if t.Column(col) != nil && envelopeCheck(c.RawExpr, col) {
				k.envelope = col
			}
		}
		t.constraints = append(t.constraints, k)
		w.m.refs = append(w.m.refs, reference{w.where(raw), t.Key(), "check", valuesIn(c.RawExpr), name})
	}
}

// keyName is the name of a primary key or a unique constraint: the one the migration gave, or the one PostgreSQL chooses for its index.
func (w *walker) keyName(t *TableInfo, c *pg.Constraint, addition, label string) string {
	if c.Conname != "" {
		return c.Conname
	}
	return w.chooseRelationName(t.Schema, t.Name, addition, label, true)
}

// nameDataLen is PostgreSQL's NAMEDATALEN: a name is at most one byte less.
const nameDataLen = 64

// makeObjectName is PostgreSQL's makeObjectName: name1, name2 (when not empty) and label (when not empty) joined by underscores, the
// longer of the two names cut a byte at a time until the whole fits in a name, and each cut at a whole character.
func makeObjectName(name1, name2, label string) string {
	overhead := 0
	if label != "" {
		overhead += len(label) + 1
	}
	if name2 != "" {
		overhead++
	}
	avail := nameDataLen - 1 - overhead
	n1, n2 := len(name1), len(name2)
	for n1+n2 > avail {
		if n1 > n2 {
			n1--
		} else {
			n2--
		}
	}
	out := clipName(name1, n1)
	if name2 != "" {
		out += "_" + clipName(name2, n2)
	}
	if label != "" {
		out += "_" + label
	}
	return out
}

// clipName is the longest prefix of name of at most n bytes that ends at a whole character.
func clipName(name string, n int) string {
	for n > 0 && n < len(name) && !utf8.RuneStart(name[n]) {
		n--
	}
	return name[:n]
}

// nameAddition is PostgreSQL's ChooseIndexNameAddition and ChooseForeignKeyConstraintNameAddition: the column names joined by
// underscores, cut to fit in a name.
func nameAddition(cols []string) string {
	var b strings.Builder
	for _, c := range cols {
		if b.Len() > 0 {
			b.WriteString("_")
		}
		b.WriteString(c)
		if b.Len() >= nameDataLen-1 {
			break
		}
	}
	out := b.String()
	if len(out) > nameDataLen-1 {
		out = out[:nameDataLen-1]
	}
	return out
}

// constraintExists says a constraint of this name is in the schema, on any table: PostgreSQL chooses a constraint's name so that no
// two in one schema share it.
func (m *Model) constraintExists(schema, name string) bool {
	for _, t := range m.byKey {
		if t.Schema == schema && slices.Contains(t.ConstraintNames(), name) {
			return true
		}
	}
	return false
}

// relationExists says a table or an index of this name is in the schema: a key's index is a relation, named as its constraint.
func (m *Model) relationExists(schema, name string) bool {
	if _, ok := m.indexes[schema][name]; ok {
		return true
	}
	for _, t := range m.byKey {
		if t.Schema != schema {
			continue
		}
		if t.Name == name {
			return true
		}
		for _, k := range t.constraints {
			if k.index && k.name == name {
				return true
			}
		}
	}
	return false
}

// chooseConstraintName is PostgreSQL's ChooseConstraintName: the first of name1_name2_label, name1_name2_label1, ... that no
// constraint of the schema has.
func (w *walker) chooseConstraintName(schema, name1, name2, label string) string {
	for pass := 0; ; pass++ {
		name := makeObjectName(name1, name2, numbered(label, pass))
		if !w.m.constraintExists(schema, name) {
			return name
		}
	}
}

// chooseRelationName is PostgreSQL's ChooseRelationName: the first of the same names that no table or index of the schema has, nor,
// for the index of a constraint, any constraint.
func (w *walker) chooseRelationName(schema, name1, name2, label string, constraint bool) string {
	for pass := 0; ; pass++ {
		name := makeObjectName(name1, name2, numbered(label, pass))
		if !w.m.relationExists(schema, name) && (!constraint || !w.m.constraintExists(schema, name)) {
			return name
		}
	}
}

func numbered(label string, pass int) string {
	if pass == 0 {
		return label
	}
	return label + strconv.Itoa(pass)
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

// alterStep is one command of an ALTER TABLE, or one constraint it makes, with the pass PostgreSQL carries it out in.
type alterStep struct {
	pass int
	cmd  *pg.AlterTableCmd
	con  pendingConstraint
}

func (w *walker) alter(raw *pg.RawStmt, s *pg.AlterTableStmt) {
	t := w.m.byKey[relKey(s.Relation)]
	if t == nil {
		return
	}
	// PostgreSQL carries out the commands of one ALTER TABLE by passes, not in the order written: what is dropped goes first, so a
	// constraint added in the same statement may take the name of one dropped in it.
	var steps []alterStep
	for _, c := range s.Cmds {
		steps = append(steps, alterStepOf(c.GetAlterTableCmd()))
	}
	for i := 0; i < len(steps); i++ { // an added column's constraints join the passes of the others
		if st := steps[i]; st.cmd != nil && st.cmd.GetSubtype() == pg.AlterTableType_AT_AddColumn {
			if def := st.cmd.Def.GetColumnDef(); def != nil {
				for _, p := range w.addColumn(raw, t, def) {
					steps = append(steps, alterStep{pass: alterPass(p.c), con: p})
				}
			}
		}
	}
	slices.SortStableFunc(steps, func(a, b alterStep) int { return a.pass - b.pass })
	for _, st := range steps {
		if st.con.c != nil {
			w.constraint(raw, t, st.con.c, st.con.implicit, false)
			continue
		}
		w.alterCmd(t, st.cmd)
	}
}

// alterStepOf places a command of an ALTER TABLE in its pass.
func alterStepOf(cmd *pg.AlterTableCmd) alterStep {
	switch cmd.GetSubtype() {
	case pg.AlterTableType_AT_DropColumn, pg.AlterTableType_AT_DropConstraint:
		return alterStep{pass: passDrop, cmd: cmd}
	case pg.AlterTableType_AT_AlterColumnType:
		return alterStep{pass: passType, cmd: cmd}
	case pg.AlterTableType_AT_AddColumn:
		return alterStep{pass: passColumn, cmd: cmd}
	case pg.AlterTableType_AT_AddConstraint:
		if con := cmd.Def.GetConstraint(); con != nil {
			return alterStep{pass: alterPass(con), con: pendingConstraint{con, nil}}
		}
	}
	return alterStep{pass: passOther, cmd: cmd}
}

// alterCmd carries out a command of an ALTER TABLE that makes no constraint.
func (w *walker) alterCmd(t *TableInfo, cmd *pg.AlterTableCmd) {
	switch cmd.GetSubtype() {
	case pg.AlterTableType_AT_DropColumn:
		w.dropColumn(t, cmd.Name)
	case pg.AlterTableType_AT_DropConstraint:
		w.dropConstraint(t, cmd.Name)
	case pg.AlterTableType_AT_ValidateConstraint:
		for _, k := range t.constraints {
			if k.name == cmd.Name {
				k.valid = true
			}
		}
	case pg.AlterTableType_AT_AlterColumnType:
		if col := t.Column(cmd.Name); col != nil {
			if def := cmd.Def.GetColumnDef(); def != nil && def.TypeName != nil && len(def.TypeName.Names) > 0 {
				col.Type = def.TypeName.Names[len(def.TypeName.Names)-1].GetString_().GetSval()
				col.IsArray = len(def.TypeName.ArrayBounds) > 0
			}
		}
	}
}

// alterPass is the pass of an ALTER TABLE that makes a constraint: the keys before the CHECKs and the foreign keys, which share one.
func alterPass(c *pg.Constraint) int {
	p := constraintPass(c)
	if p == passForeign {
		return passCheck
	}
	return p
}

// dropColumn removes a column, and the constraints and indexes that name it, as PostgreSQL does.
func (w *walker) dropColumn(t *TableInfo, name string) {
	t.Columns = slices.DeleteFunc(t.Columns, func(c *ColumnInfo) bool { return c.Name == name })
	t.constraints = slices.DeleteFunc(t.constraints, func(k *constraintInfo) bool { return slices.Contains(k.cols, name) })
	w.m.refs = slices.DeleteFunc(w.m.refs, func(r reference) bool { return r.table == t.Key() && slices.Contains(r.cols, name) })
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
	name := s.Idxname
	if name == "" {
		var keys []string
		for _, p := range s.IndexParams {
			el := p.GetIndexElem()
			if el.GetName() != "" {
				keys = append(keys, el.GetName())
			} else {
				keys = append(keys, "expr")
			}
		}
		name = w.chooseRelationName(s.Relation.Schemaname, s.Relation.Relname, nameAddition(keys), "idx", false)
	}
	if w.m.indexes[s.Relation.Schemaname] == nil {
		w.m.indexes[s.Relation.Schemaname] = map[string]string{}
	}
	w.m.indexes[s.Relation.Schemaname][name] = s.Relation.Relname
}

// dropConstraint forgets a constraint: a key or CHECK that is gone no longer holds anything, and a column whose envelope CHECK it was no
// longer has one.
func (w *walker) dropConstraint(t *TableInfo, name string) {
	w.m.refs = slices.DeleteFunc(w.m.refs, func(r reference) bool { return r.table == t.Key() && r.name == name && name != "" })
	t.constraints = slices.DeleteFunc(t.constraints, func(k *constraintInfo) bool { return k.name == name })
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
	for _, k := range t.constraints {
		k.cols = slices.Clone(k.cols)
		for j, name := range k.cols {
			if name == s.Subname {
				k.cols[j] = s.Newname
			}
		}
		if k.envelope == s.Subname {
			k.envelope = s.Newname
		}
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
	for _, k := range t.constraints {
		if k.name == s.Subname {
			k.name = s.Newname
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
