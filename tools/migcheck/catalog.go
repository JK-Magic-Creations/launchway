package migcheck

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// column, constraint, index and policy are rows of the catalogue, kept as the rules read them.
type column struct {
	pos      int
	name     string
	dataType string
	kind     string
	notNull  bool
}

type constraint struct {
	name       string
	kind       string
	validated  bool
	refTable   int64
	columns    []int16
	refColumns []int16
	definition string
}

type index struct {
	name     string
	unique   bool
	valid    bool
	backs    bool
	keyAttrs []int16
}

type policy struct{ name, using, check string }

type table struct {
	oid         int64
	schema      string
	name        string
	rls, forced bool
	cols        []column
	constraints []constraint
	indexes     []index
	policies    []policy
}

func (t *table) key() string { return t.schema + "." + t.name }

// colName returns the name of the column with this number.
func (t *table) colName(attnum int16) string {
	for _, c := range t.cols {
		if c.pos == int(attnum) {
			return c.name
		}
	}
	return ""
}

func (t *table) col(name string) (column, bool) {
	for _, c := range t.cols {
		if c.name == name {
			return c, true
		}
	}
	return column{}, false
}

// catalogue is every table the migrations made, by object number.
type catalogue map[int64]*table

// loadCatalogue reads the tables, columns, constraints, indexes and policies of the database.
func loadCatalogue(ctx context.Context, db DBTX) (catalogue, error) {
	q := New(db)
	tables, err := q.ListTables(ctx)
	if err != nil {
		return nil, fmt.Errorf("read tables: %w", err)
	}
	cat := catalogue{}
	for _, r := range tables {
		cat[r.Oid] = &table{oid: r.Oid, schema: r.SchemaName, name: r.TableName, rls: r.RowSecurity, forced: r.RowSecurityForced}
	}
	if err := cat.loadColumns(ctx, q); err != nil {
		return nil, err
	}
	if err := cat.loadConstraints(ctx, q); err != nil {
		return nil, err
	}
	if err := cat.loadIndexes(ctx, q); err != nil {
		return nil, err
	}
	return cat, cat.loadPolicies(ctx, q)
}

func (c catalogue) loadColumns(ctx context.Context, q *Queries) error {
	rows, err := q.ListColumns(ctx)
	if err != nil {
		return fmt.Errorf("read columns: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.cols = append(t.cols, column{pos: int(r.Position), name: r.ColumnName, dataType: r.DataType, kind: r.TypeKind, notNull: r.NotNull})
		}
	}
	return nil
}

func (c catalogue) loadConstraints(ctx context.Context, q *Queries) error {
	rows, err := q.ListConstraints(ctx)
	if err != nil {
		return fmt.Errorf("read constraints: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.constraints = append(t.constraints, constraint{name: r.ConstraintName, kind: r.Kind, validated: r.IsValidated,
				refTable: r.ReferencedTableOid, columns: r.Columns, refColumns: r.ReferencedColumns, definition: r.Definition})
		}
	}
	return nil
}

func (c catalogue) loadIndexes(ctx context.Context, q *Queries) error {
	rows, err := q.ListIndexes(ctx)
	if err != nil {
		return fmt.Errorf("read indexes: %w", err)
	}
	for _, r := range rows {
		t := c[r.TableOid]
		if t == nil {
			continue
		}
		var attrs []int16
		for _, f := range strings.Fields(r.KeyColumns) {
			n, err := strconv.ParseInt(f, 10, 16)
			if err != nil {
				return fmt.Errorf("index %s has a key column %q: %w", r.IndexName, f, err)
			}
			attrs = append(attrs, int16(n))
		}
		t.indexes = append(t.indexes, index{name: r.IndexName, unique: r.IsUnique, valid: r.IsValid, backs: r.BacksConstraint, keyAttrs: attrs})
	}
	return nil
}

func (c catalogue) loadPolicies(ctx context.Context, q *Queries) error {
	rows, err := q.ListPolicies(ctx)
	if err != nil {
		return fmt.Errorf("read policies: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.policies = append(t.policies, policy{name: r.PolicyName, using: r.UsingExpression, check: r.CheckExpression})
		}
	}
	return nil
}

// CheckCatalogue reads the catalogue of a migrated database and returns what the rules refuse in it.
func CheckCatalogue(ctx context.Context, db DBTX, rules Rules) ([]Finding, error) {
	cat, err := loadCatalogue(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []Finding
	byKey := map[string]*table{}
	for _, t := range cat {
		byKey[t.key()] = t
	}
	for _, g := range rules.GlobalTables {
		if byKey[g.Table] == nil {
			out = append(out, Finding{Rule: RuleGlobalTableListed, Where: g.Table, Message: "quality/rules.json lists this table as global, but no migration makes it: remove the entry"})
		}
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, (&tableCheck{t: byKey[k], cat: cat, rules: rules}).run()...)
	}
	return out, nil
}

var (
	snake         = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	statusName    = regexp.MustCompile(`^(status|state|kind|type|phase|mode)$|_(status|state|kind|type|phase)$`)
	integerTime   = regexp.MustCompile(`(^|_)(time|ts|epoch|unix|timestamp|millis|secs|seconds)$`)
	booleanName   = regexp.MustCompile(`^(is|has|allow)_[a-z0-9_]+$`)
	suffixOfKind  = map[string]string{"p": "_pkey", "u": "_key", "f": "_fkey", "c": "_check", "x": "_excl"}
	textTypes     = map[string]bool{"text": true, "character varying": true, "character": true}
	integerTypes  = map[string]bool{"smallint": true, "integer": true, "bigint": true}
	badTimeTypes  = map[string]bool{"timestamp without time zone": true, "time without time zone": true, "time with time zone": true}
	timestampType = "timestamp with time zone"
)

// tableCheck is one table and the rules that read it.
type tableCheck struct {
	t     *table
	cat   catalogue
	rules Rules
	out   []Finding
}

func (tc *tableCheck) add(rule, what, format string, args ...any) {
	where := tc.t.key()
	if what != "" {
		where += "." + what
	}
	tc.out = append(tc.out, Finding{Rule: rule, Where: where, Message: fmt.Sprintf(format, args...)})
}

func (tc *tableCheck) run() []Finding {
	tc.names()
	tc.primaryKey()
	for _, c := range tc.t.cols {
		tc.columnRules(c)
	}
	tc.scope()
	tc.constraintRules()
	tc.indexRules()
	return tc.out
}

func (tc *tableCheck) names() {
	for _, n := range []string{tc.t.schema, tc.t.name} {
		if !snake.MatchString(n) {
			tc.add(RuleNaming, "", "the name %q is not snake_case: lower-case words joined by underscores", n)
		}
	}
	for _, c := range tc.t.cols {
		if !snake.MatchString(c.name) {
			tc.add(RuleNaming, c.name, "the column name %q is not snake_case", c.name)
		}
	}
}

func (tc *tableCheck) primaryKey() {
	var pk *constraint
	for i := range tc.t.constraints {
		if tc.t.constraints[i].kind == "p" {
			pk = &tc.t.constraints[i]
		}
	}
	if pk == nil {
		tc.add(RulePrimaryKeyUUID, "", "the table has no primary key: every table has one, made of uuid columns")
		return
	}
	for _, attnum := range pk.columns {
		name := tc.t.colName(attnum)
		if c, _ := tc.t.col(name); c.dataType != "uuid" {
			tc.add(RulePrimaryKeyUUID, name, "the primary key column is %s: ids are uuid (UUIDv7, made in Go)", c.dataType)
		}
	}
}

func (tc *tableCheck) columnRules(c column) {
	if (c.name == "id" || strings.HasSuffix(c.name, "_id")) && c.dataType != "uuid" {
		tc.add(RuleIDColumnUUID, c.name, "an id column is %s: ids are uuid, with the id made in Go", c.dataType)
	}
	tc.timeRules(c)
	if c.dataType == "boolean" && (!booleanName.MatchString(c.name) || !c.notNull) {
		tc.add(RuleBooleanColumn, c.name, "a boolean is named is_, has_ or allow_ and is NOT NULL")
	}
	if textTypes[c.dataType] || strings.HasPrefix(c.dataType, "character") {
		if statusName.MatchString(c.name) && c.kind == "b" && !tc.hasValueCheck(c.name) {
			tc.add(RuleStatusCheck, c.name, "a status written as text needs CHECK (%s IN (...)) listing its values, or an enum or a domain type", c.name)
		}
	}
}

func (tc *tableCheck) timeRules(c column) {
	switch {
	case badTimeTypes[c.dataType]:
		tc.add(RuleTimeColumn, c.name, "%s has no time zone: an instant is timestamptz named *_at", c.dataType)
	case strings.HasSuffix(c.name, "_at") && c.dataType != timestampType:
		tc.add(RuleTimeColumn, c.name, "*_at is an instant and is timestamptz, not %s", c.dataType)
	case c.dataType == timestampType && !strings.HasSuffix(c.name, "_at"):
		tc.add(RuleTimeColumn, c.name, "a timestamptz is an instant and is named *_at")
	case strings.HasSuffix(c.name, "_on") && c.dataType != "date":
		tc.add(RuleTimeColumn, c.name, "*_on is a day and is date, not %s", c.dataType)
	case c.dataType == "date" && !strings.HasSuffix(c.name, "_on"):
		tc.add(RuleTimeColumn, c.name, "a date is a day and is named *_on")
	case strings.HasSuffix(c.name, "_ms") && c.dataType != "bigint":
		tc.add(RuleTimeColumn, c.name, "*_ms is a duration and is bigint, not %s", c.dataType)
	case integerTypes[c.dataType] && integerTime.MatchString(c.name) && !strings.HasSuffix(c.name, "_ms"):
		tc.add(RuleTimeColumn, c.name, "a time held in a number: an instant is timestamptz named *_at, a day is date named *_on, a duration is bigint named *_ms")
	}
}

// hasValueCheck says whether a CHECK on this one column lists the values it may hold.
func (tc *tableCheck) hasValueCheck(name string) bool {
	for _, k := range tc.t.constraints {
		if k.kind == "c" && len(k.columns) == 1 && tc.t.colName(k.columns[0]) == name &&
			(strings.Contains(k.definition, "ANY (ARRAY[") || strings.Contains(k.definition, "= '")) {
			return true
		}
	}
	return false
}

// scope reads the Organization rules: a table is global, with a reason in the rules file, or it has the Organization
// column first, row-level security enabled and forced, and a policy on the column.
func (tc *tableCheck) scope() {
	col := tc.rules.ScopeColumn
	c, has := tc.t.col(col)
	if tc.rules.isGlobal(tc.t.key()) {
		if has {
			tc.add(RuleGlobalTableNoReason, col, "the table is listed as global in quality/rules.json but has an Organization column: it is one or the other")
		}
		return
	}
	switch {
	case !has:
		tc.add(RuleScopeColumn, "", "the table has no %s column: it belongs to an Organization (%s uuid NOT NULL, first), or it is listed as global with a reason in quality/rules.json", col, col)
	case c.dataType != "uuid" || !c.notNull || c.pos != tc.t.cols[0].pos:
		tc.add(RuleScopeColumn, col, "the Organization column is uuid, NOT NULL and the first column of the table")
	}
	if !tc.t.rls || !tc.t.forced {
		tc.add(RuleRowSecurity, "", "row-level security must be ENABLED and FORCED on a table of an Organization (the owner is then bound by it too)")
	}
	if !tc.hasScopePolicy(col) {
		tc.add(RuleRowSecurity, "", "no policy compares %s: a table with row-level security and no policy shows nothing, and one with a policy that ignores %s walls nothing", col, col)
	}
}

func (tc *tableCheck) hasScopePolicy(col string) bool {
	for _, p := range tc.t.policies {
		if strings.Contains(p.using, col) {
			return true
		}
	}
	return false
}

func (tc *tableCheck) constraintRules() {
	for _, k := range tc.t.constraints {
		if suffix, ok := suffixOfKind[k.kind]; ok {
			tc.constraintName(k, suffix)
		}
		if !k.validated {
			tc.add(RuleUnvalidated, k.name, "the constraint was added NOT VALID and never validated: VALIDATE CONSTRAINT in a later migration")
		}
		if k.kind == "f" {
			tc.foreignKey(k)
		}
	}
}

func (tc *tableCheck) constraintName(k constraint, suffix string) {
	if !snake.MatchString(k.name) || !strings.HasPrefix(k.name, tc.t.name+"_") || !strings.HasSuffix(k.name, suffix) {
		tc.add(RuleNaming, k.name, "a constraint is named TABLE_..._%s: lower-case words joined by underscores, starting with the table's name", strings.TrimPrefix(suffix, "_"))
	}
}

// foreignKey reads a reference: it carries the Organization when both tables have one, and it is indexed.
func (tc *tableCheck) foreignKey(k constraint) {
	ref := tc.cat[k.refTable]
	scoped := func(t *table) bool { return t != nil && !tc.rules.isGlobal(t.key()) }
	switch {
	case ref == nil:
	case scoped(ref) && !scoped(tc.t):
		tc.add(RuleScopedForeignKey, k.name, "a global table points into %s, which belongs to an Organization", ref.key())
	case scoped(ref) && !tc.carriesScope(k, ref):
		tc.add(RuleScopedForeignKey, k.name, "a reference to %s must include %s on both sides: (%s, x_id) REFERENCES %s (%s, id), so a row cannot point into another Organization", ref.key(), tc.rules.ScopeColumn, tc.rules.ScopeColumn, ref.key(), tc.rules.ScopeColumn)
	}
	if !tc.indexed(k.columns) {
		tc.add(RuleForeignKeyIndex, k.name, "no index starts with the columns of this foreign key: deleting or changing the parent row scans the whole table")
	}
}

// carriesScope says whether the reference pairs the Organization column of this table with that of the other.
func (tc *tableCheck) carriesScope(k constraint, ref *table) bool {
	for i, attnum := range k.columns {
		if tc.t.colName(attnum) == tc.rules.ScopeColumn && i < len(k.refColumns) && ref.colName(k.refColumns[i]) == tc.rules.ScopeColumn {
			return true
		}
	}
	return false
}

// indexed says whether some index has these columns as its first ones, in any order.
func (tc *tableCheck) indexed(columns []int16) bool {
	want := slices.Clone(columns)
	slices.Sort(want)
	for _, ix := range tc.t.indexes {
		if len(ix.keyAttrs) < len(want) {
			continue
		}
		head := slices.Clone(ix.keyAttrs[:len(want)])
		slices.Sort(head)
		if slices.Equal(head, want) {
			return true
		}
	}
	return false
}

func (tc *tableCheck) indexRules() {
	scoped := !tc.rules.isGlobal(tc.t.key())
	for _, ix := range tc.t.indexes {
		if !ix.valid {
			tc.add(RuleUnvalidated, ix.name, "the index is invalid: a concurrent build failed; drop it and build it again")
		}
		if !ix.backs {
			tc.indexName(ix)
		}
		if scoped && ix.unique && (len(ix.keyAttrs) == 0 || tc.t.colName(ix.keyAttrs[0]) != tc.rules.ScopeColumn) {
			tc.add(RuleScopedUniqueIndex, ix.name, "a unique index on a table of an Organization starts with %s: uniqueness is per Organization", tc.rules.ScopeColumn)
		}
	}
}

func (tc *tableCheck) indexName(ix index) {
	suffix := "_idx"
	if ix.unique {
		suffix = "_key"
	}
	if !snake.MatchString(ix.name) || !strings.HasPrefix(ix.name, tc.t.name+"_") || !strings.HasSuffix(ix.name, suffix) {
		tc.add(RuleNaming, ix.name, "an index is named TABLE_COLUMNS_%s (unique) or TABLE_COLUMNS_idx: lower-case words joined by underscores, starting with the table's name", "key")
	}
}
