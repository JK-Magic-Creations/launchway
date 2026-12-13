package migcheck

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// What an expression may call and use is a closed list. Anything not on a list is refused, so a function nobody thought
// of (one that runs text as SQL, reads the catalogue, takes a lock, sends a notice, changes a setting) is refused for
// being unknown, not for being on a list of bad things. The lists are pinned by tests: a change shows in review.

// migrationFunctions are the functions a migration's expressions (CHECK, DEFAULT, index expression and predicate,
// partition bound) may call: pure functions of their arguments, and the time functions. position and substring are there for an
// index on a part of a key (the bucket of an Organization's id, which servers share work by).
func migrationFunctions() []string {
	return []string{"now", "transaction_timestamp", "lower", "upper", "length", "char_length", "octet_length", "btrim", "ltrim", "rtrim",
		"abs", "jsonb_typeof", "jsonb_array_length", "starts_with", "position", "substring"}
}

// applicationFunctions are the functions a query of the application may call: row and text functions, aggregates and
// window functions, and the placeholders sqlc reads.
func applicationFunctions() []string {
	return append(slices.Clone(migrationFunctions()), "count", "sum", "min", "max", "avg", "bool_and", "bool_or", "array_agg", "string_agg",
		"jsonb_agg", "jsonb_build_object", "jsonb_build_array", "row_number", "rank", "dense_rank", "lag", "lead", "unnest", "array_length",
		"cardinality", "date_part", "date_trunc", "make_interval", "to_char", "split_part", "replace", "concat", "round", "floor", "ceil",
		"greatest", "least", "extract", "timezone", "sqlc.arg", "sqlc.narg", "sqlc.slice", "sqlc.embed")
}

// systemFunctions are what the queries of the data layer's own bookkeeping and of the migration check add: catalogue
// functions and the migration lock.
func systemFunctions() []string {
	return []string{"current_database", "has_table_privilege", "has_schema_privilege", "has_function_privilege", "has_database_privilege",
		"pg_get_expr", "pg_get_constraintdef", "format_type", "aclexplode", "to_regclass", "shobj_description", "pg_try_advisory_lock",
		"pg_advisory_unlock"}
}

// tenancyFunctions are what only the queries of the tenancy part add to the system's: the binding of a transaction to an
// Organization (set_config, and the kernel's function that binds and holds the state still), the lock on one Organization,
// and the kernel's batched delete. No other directory of queries may call them.
func tenancyFunctions() []string {
	return []string{"pg_advisory_xact_lock", "hashtextextended", "set_config", "kernel.sweep_batch", "kernel.bind_for_write"}
}

// directoryFunctions are what only the queries of the identity part add: the id of the writing transaction and the xmin of the
// reading snapshot, by which every server reads the feed of ended sessions without missing a row that committed late.
func directoryFunctions() []string {
	return []string{"pg_current_xact_id", "pg_current_snapshot", "pg_snapshot_xmin"}
}

// unitcheckFunctions are what only the queries of the end of a unit of work add to the system's: whether the transaction was
// given an id (it wrote, or locked a row), the counts of rows it wrote in each table so far, the root of a partition, and the one
// setting without which those counts are not kept. They read the transaction's own state and change nothing.
func unitcheckFunctions() []string {
	return []string{"pg_current_xact_id_if_assigned", "pg_stat_get_xact_tuples_inserted", "pg_stat_get_xact_tuples_updated",
		"pg_stat_get_xact_tuples_deleted", "pg_partition_root", "current_setting"}
}

// fixtureFunctions are what the queries of the test fixture add: they bind an Organization the way the tenancy part will,
// take locks and read settings, to prove the data layer's behaviour.
func fixtureFunctions() []string {
	return []string{"set_config", "current_setting", "pg_advisory_lock", "pg_advisory_unlock", "pg_try_advisory_lock", "pg_sleep",
		"pg_backend_pid", "current_database", "shobj_description", "query_to_xml", "format", "generate_series", "lpad", "to_hex", "right"}
}

// operators are the operators an expression may use, by the name the parser gives them. An operator named with its schema
// (OPERATOR(schema.op)) is never listed.
func operators() []string {
	return []string{"=", "<>", "!=", "<", ">", "<=", ">=", "+", "-", "*", "/", "%", "^", "||", "~~", "!~~", "~~*", "!~~*", "~", "!~", "~*", "!~*",
		"@>", "<@", "&&", "?", "?|", "?&", "->", "->>", "#>", "#>>", "@", "BETWEEN", "NOT BETWEEN", "BETWEEN SYMMETRIC", "NOT BETWEEN SYMMETRIC"}
}

// refusedCasts are the kinds of type a value is never cast to: a name looked up in the catalogue, an object identifier,
// or a document.
func refusedCast(name string) bool {
	return strings.HasPrefix(name, "reg") || name == "oid" || name == "xml" || name == "xid" || name == "cid" || name == "tid"
}

// callName returns the name of a function call as the list names it: the plain name, or the name under pg_catalog or
// sqlc, or the kernel's (listed only for the queries that may call one). ok is false for any other schema.
func callName(call *pg.FuncCall) (name string, ok bool) {
	parts := make([]string, 0, len(call.Funcname))
	for _, p := range call.Funcname {
		parts = append(parts, p.GetString_().GetSval())
	}
	switch {
	case len(parts) == 1:
		return parts[0], true
	case len(parts) == 2 && parts[0] == "pg_catalog":
		return parts[1], true
	case len(parts) == 2 && parts[0] == "sqlc":
		return "sqlc." + parts[1], true
	case len(parts) == 2 && parts[0] == "kernel":
		return "kernel." + parts[1], true
	}
	return strings.Join(parts, "."), false
}

// visit calls fn for every message anywhere in the parse tree.
func visit(m protoreflect.Message, fn func(protoreflect.ProtoMessage)) {
	fn(m.Interface())
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsList() && fd.Message() != nil:
			for i := range v.List().Len() {
				visit(v.List().Get(i).Message(), fn)
			}
		case fd.Message() != nil && !fd.IsMap():
			visit(v.Message(), fn)
		}
		return true
	})
}

// fixedSubstring says a call of substring is the form that cuts by position (text, from, for, the last two whole numbers). The forms
// that take a pattern (a regular expression, or SIMILAR TO with an escape) run a pattern matcher on a value and are not allowed.
func fixedSubstring(n *pg.FuncCall) bool {
	if len(n.Args) != 3 {
		return false
	}
	for _, a := range n.Args[1:] {
		if _, whole := a.GetAConst().GetVal().(*pg.A_Const_Ival); !whole {
			return false
		}
	}
	return true
}

// problem is one thing an expression walk found: which list it broke and the words for it.
type problem struct{ rule, text string }

// expressionProblems walks a whole statement and lists every function, operator and cast outside the closed lists.
// functions is the list of function names that may be called; casts says whether casts to catalogue-lookup types are refused.
func expressionProblems(stmt *pg.Node, functions []string, rules [3]string, casts bool) []problem {
	var out []problem
	envelope := envelopeCalls(stmt)
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.FuncCall:
			if p, bad := functionProblem(n, functions, envelope, rules[0]); bad {
				out = append(out, p)
			}
		case *pg.A_Expr:
			if len(n.Name) != 1 || !slices.Contains(operators(), n.Name[0].GetString_().GetSval()) {
				out = append(out, problem{rules[1], "the operator " + operatorName(n) + " is not on the list of operators this may use"})
			}
		case *pg.TypeCast:
			if !casts {
				return
			}
			if names := n.TypeName.GetNames(); len(names) > 0 && refusedCast(names[len(names)-1].GetString_().GetSval()) {
				out = append(out, problem{rules[0], "a cast to " + names[len(names)-1].GetString_().GetSval() + " looks a name up in the catalogue"})
			}
		case *pg.XmlExpr, *pg.XmlSerialize:
			out = append(out, problem{rules[2], "XML functions run text as documents and are not allowed"})
		case *pg.CollateClause:
			out = append(out, problem{rules[2], "a collation in an expression is not allowed: the database's collation is the one"})
		}
	})
	return out
}

// functionProblem says whether a call is outside the list of functions: get_byte is allowed only inside the envelope CHECK, and
// substring only in the form that cuts by position.
func functionProblem(n *pg.FuncCall, functions []string, envelope map[*pg.FuncCall]bool, rule string) (problem, bool) {
	name, ok := callName(n)
	if ok && name == "get_byte" && envelope[n] {
		return problem{}, false
	}
	if ok && slices.Contains(functions, name) && (name != "substring" || fixedSubstring(n)) {
		return problem{}, false
	}
	return problem{rule, "the function " + name + " is not on the list of functions this may call (substring only as substring(text from n for m), with whole numbers: its other forms take a pattern)"}, true
}

// envelopeCalls finds the calls of get_byte that are part of the CHECK every sealed column carries: nothing else may call it, since it
// reads one byte of a value and so is a way to look inside a column.
func envelopeCalls(stmt *pg.Node) map[*pg.FuncCall]bool {
	out := map[*pg.FuncCall]bool{}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		c, ok := m.(*pg.Constraint)
		if !ok || c.Contype != pg.ConstrType_CONSTR_CHECK || c.RawExpr == nil {
			return
		}
		for _, name := range columnsIn(c.RawExpr) {
			if !envelopeCheck(c.RawExpr, name) {
				continue
			}
			visit(c.RawExpr.ProtoReflect(), func(inner protoreflect.ProtoMessage) {
				if call, isCall := inner.(*pg.FuncCall); isCall {
					out[call] = true
				}
			})
		}
	})
	return out
}

func operatorName(e *pg.A_Expr) string {
	parts := make([]string, 0, len(e.Name))
	for _, p := range e.Name {
		parts = append(parts, p.GetString_().GetSval())
	}
	return strings.Join(parts, ".")
}

func identifier() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]*$`) }

// badIdentifier says whether a name is outside the one form every name takes: lower-case words and digits joined by
// underscores, at most 63 bytes (what PostgreSQL keeps), so nothing quoted or odd is ever created.
func badIdentifier(name string) bool {
	return name != "" && (len(name) > 63 || !identifier().MatchString(name))
}

// nameProblems walks a statement and lists every table, column, constraint, index and schema name that is not an
// identifier of the one form.
func nameProblems(stmt *pg.Node) []string {
	var out []string
	check := func(kind, name string) {
		if badIdentifier(name) {
			out = append(out, kind+" name "+strconv.Quote(name)+" is not lower-case letters, digits and underscores starting with a letter, up to 63 bytes")
		}
	}
	strs := func(kind string, nodes []*pg.Node) {
		for _, n := range nodes {
			check(kind, n.GetString_().GetSval())
		}
	}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.RangeVar:
			check("schema", n.Schemaname)
			check("table", n.Relname)
		case *pg.ColumnDef:
			check("column", n.Colname)
		case *pg.Constraint:
			check("constraint", n.Conname)
			strs("column", n.Keys)
			strs("column", n.FkAttrs)
			strs("column", n.PkAttrs)
			strs("column", n.Including)
		case *pg.IndexStmt:
			check("index", n.Idxname)
		case *pg.IndexElem:
			check("column", n.Name)
		case *pg.RenameStmt:
			check("new", n.Newname)
			check("old", n.Subname)
		case *pg.AlterTableCmd:
			check("column or constraint", n.Name)
		case *pg.PartitionElem:
			check("column", n.Name)
		}
	})
	return out
}
