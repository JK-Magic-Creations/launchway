package migcheck

import (
	"slices"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// A CHECK that only lists the words a column may hold, col IN ('a', 'b') or the form col = ANY (ARRAY['a', 'b']) that PostgreSQL
// prints for it, can be widened before a rollout: the older build writes only words the narrower list allowed, and every one of them
// passes the wider list. The check decides it on the parsed statements and on nothing else. A file may drop such a CHECK, which the
// model of the earlier files knows by its name, and add under any name a CHECK on the same column and the same table that lists
// every word of the dropped one and at least one more, NOT VALID, when both are in the file. The pair is one change: the added
// constraint is owed a VALIDATE CONSTRAINT in a later file, and the check fails at the end of the set if it never gets one. The
// older build must still read the new word, which no check can see.

// wordList is a CHECK that lists the words of one column.
type wordList struct {
	col   string
	words []string
}

// wordsOf reads the expression of a CHECK as a list of words of one column; ok is false for any other form: another operator, a
// cast, a NOT, an OR or an AND, a name that is not a plain column, or an element that is not a string literal.
func wordsOf(expr *pg.Node) (wordList, bool) {
	ae := expr.GetAExpr()
	if ae == nil || len(ae.Name) != 1 || ae.Name[0].GetString_().GetSval() != "=" {
		return wordList{}, false
	}
	ref := ae.Lexpr.GetColumnRef()
	if ref == nil || len(ref.Fields) != 1 || ref.Fields[0].GetString_() == nil {
		return wordList{}, false
	}
	var items []*pg.Node
	switch ae.Kind {
	case pg.A_Expr_Kind_AEXPR_IN:
		items = ae.Rexpr.GetList().GetItems()
	case pg.A_Expr_Kind_AEXPR_OP_ANY:
		items = ae.Rexpr.GetAArrayExpr().GetElements()
	default:
		return wordList{}, false
	}
	out := wordList{col: ref.Fields[0].GetString_().GetSval()}
	for _, it := range items {
		c := it.GetAConst()
		if c == nil || c.Isnull || c.GetSval() == nil {
			return wordList{}, false
		}
		out.words = append(out.words, c.GetSval().GetSval())
	}
	return out, len(out.words) > 0
}

// widens says whether a lists every word of b and at least one more, on the same column.
func (a wordList) widens(b wordList) bool {
	if a.col != b.col {
		return false
	}
	have := map[string]bool{}
	for _, w := range a.words {
		have[w] = true
	}
	for _, w := range b.words {
		if !have[w] {
			return false
		}
		delete(have, w)
	}
	return len(have) > 0
}

// added is a word-list CHECK a file adds NOT VALID, and whether a drop has taken it for its pair.
type added struct {
	name string
	list wordList
	used bool
}

// widenCandidates reads the ALTER TABLE statements of the file: the constraints each table drops, by name, and the word-list CHECKs
// it adds NOT VALID, both by schema.table.
func widenCandidates(tree *pg.ParseResult) (drops map[string][]string, adds map[string][]*added) {
	drops, adds = map[string][]string{}, map[string][]*added{}
	for _, raw := range tree.Stmts {
		s := raw.Stmt.GetAlterTableStmt()
		if s == nil || s.Relation == nil || s.Objtype != pg.ObjectType_OBJECT_TABLE {
			continue
		}
		key := s.Relation.Schemaname + "." + s.Relation.Relname
		for _, c := range s.Cmds {
			if cmd := c.GetAlterTableCmd(); cmd != nil {
				noteCandidate(key, cmd, drops, adds)
			}
		}
	}
	return drops, adds
}

// noteCandidate files one command of an ALTER TABLE as a plain drop of a constraint or as the NOT VALID add of a word list.
func noteCandidate(key string, cmd *pg.AlterTableCmd, drops map[string][]string, adds map[string][]*added) {
	switch {
	case cmd.Subtype == pg.AlterTableType_AT_DropConstraint && !cmd.MissingOk && cmd.Behavior != pg.DropBehavior_DROP_CASCADE:
		drops[key] = append(drops[key], cmd.Name)
	case cmd.Subtype == pg.AlterTableType_AT_AddConstraint:
		con := cmd.Def.GetConstraint()
		if con == nil || con.Contype != pg.ConstrType_CONSTR_CHECK || !con.SkipValidation || con.Conname == "" {
			return
		}
		if list, ok := wordsOf(con.RawExpr); ok {
			adds[key] = append(adds[key], &added{name: con.Conname, list: list})
		}
	}
}

// widenings reads the file before its statements are judged: the constraints it drops and the constraints it adds NOT VALID that make
// a pair, as schema.table.name. The statements judge by the pairs; nothing else in the file is excused.
func (fc *fileCheck) widenings(tree *pg.ParseResult) {
	if fc.contract || !fc.m.Transactional {
		return
	}
	drops, adds := widenCandidates(tree)
	for key, names := range drops {
		for _, name := range names {
			old := fc.st.shape.checks[key+"."+name] // a constraint the model does not know is the empty list, which nothing widens
			i := slices.IndexFunc(adds[key], func(a *added) bool { return !a.used && a.list.widens(old) })
			if i < 0 {
				continue
			}
			adds[key][i].used = true
			fc.widenDrop[key+"."+name] = true
			fc.widenAdd[key+"."+adds[key][i].name] = true
		}
	}
}
