package migcheck

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/tools/migcheck/internal/catq"
)

// column, constraint, index and policy are rows of the catalogue, kept as the rules read them.
type column struct {
	pos      int
	name     string
	dataType string
	// baseType is the type once a domain is replaced by what it is made of and an array by what it holds.
	baseType string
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
	inherited  bool
}

type index struct {
	name     string
	unique   bool
	valid    bool
	backs    bool
	keyAttrs []int16
	// inherited is an index of a partition that belongs to the index of its parent: it takes the parent's name.
	inherited bool
}

type policy struct {
	name, command, using, check string
	permissive, everyone        bool
}

type table struct {
	oid           int64
	schema        string
	name          string
	rls, forced   bool
	isPartition   bool
	isPartitioned bool
	// parent is the object number of the partitioned table this one is a partition of, or 0.
	parent      int64
	persistence string
	cols        []column
	constraints []constraint
	indexes     []index
	policies    []policy
	// marks are the triggers of the mark of a write on the table.
	marks []mark
}

// mark is one trigger of the mark of a write on a table: its name, its type bits (the events, the timing and the level, as the
// catalogue keeps them), the names of its transition tables, its arguments, its function and whether it fires.
type mark struct {
	name, definition string
	fires            bool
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
func loadCatalogue(ctx context.Context, db catq.DBTX) (catalogue, error) {
	q := catq.New(db)
	tables, err := q.ListTables(ctx)
	if err != nil {
		return nil, fmt.Errorf("read tables: %w", err)
	}
	cat := catalogue{}
	for _, r := range tables {
		cat[r.Oid] = &table{oid: r.Oid, schema: r.SchemaName, name: r.TableName, rls: r.RowSecurity, forced: r.RowSecurityForced, isPartition: r.IsPartition, isPartitioned: r.IsPartitioned, parent: r.ParentOid, persistence: r.Persistence}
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
	if err := cat.loadPolicies(ctx, q); err != nil {
		return nil, err
	}
	return cat, cat.loadMarks(ctx, q)
}

func (c catalogue) loadMarks(ctx context.Context, q *catq.Queries) error {
	rows, err := q.ListMarks(ctx)
	if err != nil {
		return fmt.Errorf("read the triggers of the mark: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.marks = append(t.marks, mark{name: r.TriggerName, definition: r.Definition, fires: r.Fires})
		}
	}
	return nil
}

// The type bits of a trigger, as the catalogue keeps them: one bit for each event; no bit for AFTER or FOR EACH STATEMENT.
const (
	triggerInsert   = 4
	triggerDelete   = 8
	triggerUpdate   = 16
	triggerTruncate = 32
)

// marksHeld says whether the triggers of the mark a table has are exactly those kernel.wall gives a table behind the wall
// (data.WallTriggers), firing, in the order of their names: the four marks of a write and, on a table that holds rows, the deferred
// check at commit.
func marksHeld(have []mark, table, root string, leaf bool) bool {
	want := data.WallTriggers(table, root, leaf)
	if len(have) != len(want) {
		return false
	}
	for i, w := range want {
		if have[i].name != w.Name || !have[i].fires || !w.Holds(have[i].definition, table, root) {
			return false
		}
	}
	return true
}

func (c catalogue) loadColumns(ctx context.Context, q *catq.Queries) error {
	rows, err := q.ListColumns(ctx)
	if err != nil {
		return fmt.Errorf("read columns: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.cols = append(t.cols, column{pos: int(r.Position), name: r.ColumnName, dataType: r.DataType, baseType: r.BaseType, kind: r.TypeKind, notNull: r.NotNull})
		}
	}
	return nil
}

func (c catalogue) loadConstraints(ctx context.Context, q *catq.Queries) error {
	rows, err := q.ListConstraints(ctx)
	if err != nil {
		return fmt.Errorf("read constraints: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.constraints = append(t.constraints, constraint{name: r.ConstraintName, kind: r.Kind, validated: r.IsValidated,
				refTable: r.ReferencedTableOid, columns: r.Columns, refColumns: r.ReferencedColumns, definition: r.Definition, inherited: r.IsInherited})
		}
	}
	return nil
}

func (c catalogue) loadIndexes(ctx context.Context, q *catq.Queries) error {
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
		t.indexes = append(t.indexes, index{name: r.IndexName, unique: r.IsUnique, valid: r.IsValid, backs: r.BacksConstraint, keyAttrs: attrs, inherited: r.IsInherited})
	}
	return nil
}

func (c catalogue) loadPolicies(ctx context.Context, q *catq.Queries) error {
	rows, err := q.ListPolicies(ctx)
	if err != nil {
		return fmt.Errorf("read policies: %w", err)
	}
	for _, r := range rows {
		if t := c[r.TableOid]; t != nil {
			t.policies = append(t.policies, policy{name: r.PolicyName, command: r.Command, permissive: r.IsPermissive, everyone: r.IsForEveryone, using: r.UsingExpression, check: r.CheckExpression})
		}
	}
	return nil
}

// canonicalPolicy is the one policy a table of an Organization has, as the catalogue prints it: kernel.wall makes it, and
// the check compares what a table has with it to the letter.
const canonicalPolicyName = "org_wall"

// canonicalPolicyExpr is the policy's condition, built from the one setting name the data layer defines.
func canonicalPolicyExpr() string {
	return "(org_id = (NULLIF(current_setting('" + data.OrgSetting + "'::text, true), ''::text))::uuid)"
}

// handledRelations are the kinds of relation the check reads: tables, partitioned tables and their indexes. Any other kind
// (a view, a sequence, a foreign table) is refused, so a kind nobody thought of is not skipped.
func handledRelations() map[string]bool {
	return map[string]bool{"r": true, "p": true, "i": true, "I": true}
}

// CheckCatalogue reads the catalogue of a migrated database and returns what the rules refuse in it. schemas are the
// schemas the sources own (each source owns the schema of its name); anything outside them is refused.
func CheckCatalogue(ctx context.Context, db catq.DBTX, rules Rules, schemas []string) ([]Finding, error) {
	cat, err := loadCatalogue(ctx, db)
	if err != nil {
		return nil, err
	}
	out, err := checkObjects(ctx, db, schemas)
	if err != nil {
		return nil, err
	}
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

// checkObjects refuses relations of a kind the check does not read, objects a migration may not make, and anything
// outside the schemas the sources own.
func checkObjects(ctx context.Context, db catq.DBTX, schemas []string) ([]Finding, error) {
	q := catq.New(db)
	relations, err := q.ListRelations(ctx)
	if err != nil {
		return nil, fmt.Errorf("read relations: %w", err)
	}
	var out []Finding
	for _, r := range relations {
		where := r.SchemaName + "." + r.RelationName
		switch {
		case !handledRelations()[r.Kind]:
			out = append(out, Finding{Rule: RuleRelationKind, Where: where, Message: fmt.Sprintf("a relation of kind %q (a view, a sequence, a foreign table or another kind) is not one the check reads, and none is made by a migration", r.Kind)})
		case !slices.Contains(schemas, r.SchemaName):
			out = append(out, Finding{Rule: RuleSchemaOwner, Where: where, Message: "this relation is in a schema no source owns: a source owns the one schema named after it"})
		}
	}
	objects, err := q.ListObjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("read objects: %w", err)
	}
	for _, o := range objects {
		if f, bad := unlistedObject(o, schemas); bad {
			out = append(out, f)
		}
	}
	return out, nil
}

// unlistedObject says whether an object is one a migration may not make: only the schemas of the sources, the setup's
// guard and the kernel's own functions and triggers are listed.
func unlistedObject(o catq.ListObjectsRow, schemas []string) (Finding, bool) {
	switch {
	case o.Kind == "schema" && !slices.Contains(schemas, o.SchemaName) && o.SchemaName != "public" && o.SchemaName != "lw_guard":
		return Finding{Rule: RuleSchemaOwner, Where: o.SchemaName, Message: "this schema belongs to no source: a source owns the one schema named after it"}, true
	case o.Kind == "schema", o.Kind == "function" && o.SchemaName == "lw_guard", o.Kind == "function" && o.SchemaName == "kernel" && slices.Contains(kernelFunctions(), o.ObjectName),
		o.Kind == "trigger" && o.SchemaName == "kernel" && slices.Contains(kernelTriggers(), o.ObjectName),
		o.Kind == "trigger" && (strings.HasPrefix(o.ObjectName, "unit_written_") || o.ObjectName == "unit_commit"): // held to what kernel.wall makes, table by table
		return Finding{}, false
	}
	return Finding{Rule: RuleUnlistedObject, Where: o.SchemaName + "." + o.ObjectName, Message: fmt.Sprintf("a %s is not something a migration makes", o.Kind)}, true
}

// kernelFunctions and kernelTriggers are the objects of the kernel's own migrations that are not relations: the wall, the
// door for writers, the sweep's one statement, the guard of the table of Organizations, the guard of the table of the job
// queue's round (a transaction bound to one Organization writes only its own row of it) the guard of the ledger's erasure
// (a row is deleted only while its Organization is being deleted) and the guard of the door that records nothing (no change that
// must be recorded is made under the mark of housekeeping, on the tables of Organizations, of their settings, of operators and of people). A new one is a
// design decision.
func kernelFunctions() []string {
	return []string{"wall", "bind_for_write", "sweep_batch", "organizations_guard", "org_keys_destroyed_stay", "job_orgs_bound", "job_counts_inserted", "job_counts_deleted", "job_counts_updated", "ledger_erasable", "refuse_unrecorded", "unit_written", "unit_recorded", "unit_commit", "host_tokens_owner_only", "host_members_owner_only", "host_memberships_owner_only", "storage_roots_owner_only"}
}
func kernelTriggers() []string {
	return []string{"organizations_guard", "org_keys_destroyed_stay", "job_orgs_bound", "job_counts_bound", "job_count_changes_bound", "job_wakes_bound", "jobs_counted_on_insert", "jobs_counted_on_update", "jobs_counted_on_delete", "record_entries_erasable", "record_private_erasable", "organizations_recorded", "organization_limits_recorded", "reserved_slugs_recorded", "directory_keys_recorded", "peer_keys_recorded", "operators_recorded", "operator_passkeys_recorded", "people_recorded", "person_passkeys_recorded", "person_ssh_keys_recorded", "deploy_keys_recorded", "identity_connections_recorded", "external_identities_recorded", "memberships_recorded", "module_settings_recorded", "unit_recorded", "tokens_host_owner_only", "members_host_owner_only", "memberships_host_owner_only", "storage_roots_owner_only"}
}

func snake() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]*$`) }
func statusName() *regexp.Regexp {
	return regexp.MustCompile(`^(status|state|kind|type|phase|mode)$|_(status|state|kind|type|phase)$`)
}
func integerTime() *regexp.Regexp {
	return regexp.MustCompile(`(^|_)(time|ts|epoch|unix|timestamp|millis|secs|seconds)$`)
}
func booleanName() *regexp.Regexp { return regexp.MustCompile(`^(is|has|allow)_[a-z0-9_]+$`) }

func suffixOfKind() map[string]string {
	return map[string]string{"p": "_pkey", "u": "_key", "f": "_fkey", "c": "_check", "x": "_excl"}
}

func isTextType(t string) bool { return t == "text" || strings.HasPrefix(t, "character") }

func isIntegerType(t string) bool { return t == "smallint" || t == "integer" || t == "bigint" }

func isBadTimeType(t string) bool {
	return t == "timestamp without time zone" || t == "time without time zone" || t == "time with time zone"
}

const timestampType = "timestamp with time zone"

// tableCheck is one table and the rules that read it.
type tableCheck struct {
	t     *table
	cat   catalogue
	rules Rules
	out   []Finding
}

// isGlobal says whether a table is listed as global, or is a partition of one that is: a partition is the table it belongs to.
func (tc *tableCheck) isGlobal(t *table) bool {
	for hops := 0; t != nil && hops < 8; hops++ {
		if tc.rules.isGlobal(t.key()) {
			return true
		}
		t = tc.cat[t.parent]
	}
	return false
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
	if tc.t.persistence != "p" {
		tc.add(RuleRelationKind, "", "the table is not a plain, logged table")
	}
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
		if !snake().MatchString(n) {
			tc.add(RuleNaming, "", "the name %q is not snake_case: lower-case words joined by underscores", n)
		}
	}
	for _, c := range tc.t.cols {
		if !snake().MatchString(c.name) {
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
		c, _ := tc.t.col(name)
		// The key of a partitioned table must hold the column the table is partitioned by, which is a time.
		if partitioned := tc.t.isPartition || tc.t.isPartitioned; partitioned && (c.dataType == timestampType || c.dataType == "date") {
			continue
		}
		if c.dataType != "uuid" {
			tc.add(RulePrimaryKeyUUID, name, "the primary key column is %s: ids are uuid (UUIDv7, made in Go)", c.dataType)
		}
	}
}

// columnRules reads a column by the type it comes to: a domain is replaced by what it is made of and an array by what
// it holds, so wrapping a type does not hide it.
func (tc *tableCheck) columnRules(c column) {
	c.dataType = c.baseType
	if (c.name == "id" || strings.HasSuffix(c.name, "_id")) && c.dataType != "uuid" {
		tc.add(RuleIDColumnUUID, c.name, "an id column is %s: ids are uuid, with the id made in Go", c.dataType)
	}
	tc.timeRules(c)
	if c.dataType == "boolean" && (!booleanName().MatchString(c.name) || !c.notNull) {
		tc.add(RuleBooleanColumn, c.name, "a boolean is named is_, has_ or allow_ and is NOT NULL")
	}
	if isTextType(c.dataType) && statusName().MatchString(c.name) && !tc.hasValueCheck(c.name) {
		tc.add(RuleStatusCheck, c.name, "a status written as text needs CHECK (%s IN (...)) listing its values (a domain or an enum cannot be made)", c.name)
	}
}

func (tc *tableCheck) timeRules(c column) {
	switch {
	case isBadTimeType(c.dataType):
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
	case isIntegerType(c.dataType) && integerTime().MatchString(c.name) && !strings.HasSuffix(c.name, "_ms"):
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
	if tc.isGlobal(tc.t) {
		if has {
			tc.add(RuleGlobalTableNoReason, col, "the table is listed as global in quality/rules.json but has an Organization column: it is one or the other")
		}
		if len(tc.t.marks) != 0 {
			tc.add(RuleWallMark, "", "a table outside the wall carries a trigger of the mark of a write: only kernel.wall gives them, with the wall")
		}
		return
	}
	switch {
	case !has:
		tc.add(RuleScopeColumn, "", "the table has no %s column: it belongs to an Organization (%s uuid NOT NULL, first), or it is listed as global with a reason in quality/rules.json", col, col)
	case c.dataType != "uuid" || !c.notNull || c.pos != tc.t.cols[0].pos:
		tc.add(RuleScopeColumn, col, "the Organization column is uuid, NOT NULL and the first column of the table")
	}
	tc.walledID()
	if !tc.t.rls || !tc.t.forced {
		tc.add(RuleRowSecurity, "", "row-level security must be ENABLED and FORCED on a table of an Organization (the owner is then bound by it too): SELECT kernel.wall('%s')", tc.t.key())
	}
	tc.policies()
	tc.marks()
}

// marks compares the triggers of the mark of a write on a table behind the wall with the four kernel.wall makes, exactly: a
// table cannot have its row-level security without them, nor them without it, and none of them can be changed or turned off.
func (tc *tableCheck) marks() {
	root := tc.t
	for root.parent != 0 && tc.cat[root.parent] != nil {
		root = tc.cat[root.parent]
	}
	if !marksHeld(tc.t.marks, tc.t.key(), root.key(), !tc.t.isPartitioned) {
		tc.add(RuleWallMark, "", "a table behind the wall has exactly the triggers kernel.wall makes (data.WallTriggers: the marks to the letter, the check at commit to its digest); this one has %v", tc.t.marks)
	}
}

// walledID holds a table of an Organization to the one shape the sweep and the paging rely on: a column id of type uuid, part
// of the primary key. The sweep deletes in batches by (org_id, id) and a listing pages by id, so a table without it cannot be
// swept or walked in order.
func (tc *tableCheck) walledID() {
	c, has := tc.t.col("id")
	if !has || c.dataType != "uuid" {
		tc.add(RuleWalledID, "id", "a table of an Organization has a column id of type uuid: the deletion sweep works by (org_id, id) and listings page by id")
		return
	}
	for i := range tc.t.constraints {
		if k := tc.t.constraints[i]; k.kind == "p" && slices.ContainsFunc(k.columns, func(a int16) bool { return int(a) == c.pos }) {
			return
		}
	}
	tc.add(RuleWalledID, "id", "the column id of a table of an Organization is part of its primary key")
}

// policies compares the policies of a table with the one canonical policy, exactly: one policy, for every command and
// every role, permissive, with the expression kernel.wall writes for both reading and writing. No extra policy can then
// widen what a session sees (permissive policies add up), and none can be narrowed into one that walls nothing.
func (tc *tableCheck) policies() {
	if len(tc.t.policies) != 1 {
		tc.add(RulePolicyExact, "", "a table of an Organization has exactly one policy, the one kernel.wall makes; this one has %d", len(tc.t.policies))
		return
	}
	p := tc.t.policies[0]
	if p.name != canonicalPolicyName || p.command != "*" || !p.permissive || !p.everyone || p.using != canonicalPolicyExpr() || p.check != canonicalPolicyExpr() {
		tc.add(RulePolicyExact, p.name, "the policy is not the one kernel.wall makes (name %s, all commands, all roles, USING and WITH CHECK %s)", canonicalPolicyName, canonicalPolicyExpr())
	}
}

func (tc *tableCheck) constraintRules() {
	for _, k := range tc.t.constraints {
		if suffix, ok := suffixOfKind()[k.kind]; ok && !k.inherited {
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
	if !snake().MatchString(k.name) || !strings.HasPrefix(k.name, tc.t.name+"_") || !strings.HasSuffix(k.name, suffix) {
		tc.add(RuleNaming, k.name, "a constraint is named TABLE_..._%s: lower-case words joined by underscores, starting with the table's name", strings.TrimPrefix(suffix, "_"))
	}
}

// foreignKey reads a reference: it carries the Organization when both tables have one, and it is indexed.
func (tc *tableCheck) foreignKey(k constraint) {
	ref := tc.cat[k.refTable]
	scoped := func(t *table) bool { return t != nil && !tc.isGlobal(t) }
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
	scoped := !tc.isGlobal(tc.t)
	for _, ix := range tc.t.indexes {
		if !ix.valid {
			tc.add(RuleUnvalidated, ix.name, "the index is invalid: a concurrent build failed; drop it and build it again")
		}
		if !ix.backs && !ix.inherited {
			tc.indexName(ix)
		}
		leads := len(ix.keyAttrs) > 0 && tc.t.colName(ix.keyAttrs[0]) == tc.rules.ScopeColumn
		switch {
		case !scoped || leads:
		case ix.unique:
			tc.add(RuleScopedUniqueIndex, ix.name, "a unique index on a table of an Organization starts with %s: uniqueness is per Organization", tc.rules.ScopeColumn)
		case !tc.rules.isUnscopedIndex(tc.t.schema + "." + ix.name):
			tc.add(RuleScopedIndex, ix.name, "an index on a table of an Organization starts with %s: every query of the table filters by it, so an index that does not lead with it is scanned for every Organization; a deliberate exception is listed, with its reason, in quality/rules.json", tc.rules.ScopeColumn)
		}
	}
}

func (tc *tableCheck) indexName(ix index) {
	suffix := "_idx"
	if ix.unique {
		suffix = "_key"
	}
	if !snake().MatchString(ix.name) || !strings.HasPrefix(ix.name, tc.t.name+"_") || !strings.HasSuffix(ix.name, suffix) {
		tc.add(RuleNaming, ix.name, "an index is named TABLE_COLUMNS_%s (unique) or TABLE_COLUMNS_idx: lower-case words joined by underscores, starting with the table's name", "key")
	}
}
