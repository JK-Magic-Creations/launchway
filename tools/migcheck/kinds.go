package migcheck

import (
	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The two kinds of migration file. An expanding file (NNNN_name.sql) only adds: the build before it keeps working on the schema
// it leaves, so it is applied before the rollout of the build that needs it. A removing file (NNNN_contract_name.sql) takes away
// or tightens what an older build may still use, so it is applied after the rollout, when no such build runs (`server migrate
// -removing`). The rules below hold each file to the kind its name declares: drop and rename refuse a removal in an expanding
// file, expand-tightens refuses a constraint an older build's writes would meet, and removing-shape refuses a removing file that
// adds anything or removes nothing.

// tightens records that a constraint is added to a table that an earlier file made. A constraint that reads only columns this file
// adds holds nothing an older build writes (it does not know those columns); any other is a tightening, refused in an expanding file
// and counted as the work of a removing one.
func (fc *fileCheck) tightens(raw *pg.RawStmt, key string, con *pg.Constraint, fresh bool) {
	if fresh || !fc.existing(key) {
		return
	}
	cols, known := constraintColumns(con)
	tight := !known
	for _, c := range cols {
		if !fc.added[key+"."+c] {
			tight = true
		}
	}
	if !tight {
		return
	}
	if fc.contract {
		fc.removes++
		return
	}
	fc.add(RuleExpandTightens, raw, "a constraint added to %s reads columns an older build still writes: during a rollout its writes would be refused. Add it in a removing file, NNNN_contract_name.sql, applied after the rollout", key)
}

// constraintColumns lists the columns a constraint reads; known is false when they cannot be told (a constraint made from an index).
func constraintColumns(con *pg.Constraint) (cols []string, known bool) {
	switch con.Contype {
	case pg.ConstrType_CONSTR_CHECK:
		if con.RawExpr == nil {
			return nil, false
		}
		visit(con.RawExpr.ProtoReflect(), func(m protoreflect.ProtoMessage) {
			ref, ok := m.(*pg.ColumnRef)
			if !ok || len(ref.Fields) == 0 {
				return
			}
			if s := ref.Fields[len(ref.Fields)-1].GetString_(); s != nil {
				cols = append(cols, s.GetSval())
			}
		})
		return cols, true
	case pg.ConstrType_CONSTR_FOREIGN:
		for _, n := range con.FkAttrs {
			cols = append(cols, n.GetString_().GetSval())
		}
		return cols, len(cols) > 0
	case pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
		for _, n := range con.Keys {
			cols = append(cols, n.GetString_().GetSval())
		}
		return cols, con.Indexname == "" && len(cols) > 0
	}
	return nil, false
}

// addsInRemoving refuses a statement that adds something in a removing file: what it adds would wait for the job after the rollout,
// while the build being rolled out may already need it.
func (fc *fileCheck) addsInRemoving(raw *pg.RawStmt, what string) {
	if fc.contract {
		fc.add(RuleRemovingShape, raw, "a removing file (NNNN_contract_name.sql) is applied after the rollout and only removes or tightens: %s belongs in an expanding file applied before it", what)
	}
}

// removingDone refuses a removing file that removes nothing: it would hold back, until after the rollout, statements that are not a
// removal at all.
func (fc *fileCheck) removingDone() {
	if fc.contract && fc.removes == 0 {
		fc.add(RuleRemovingShape, nil, "a file named NNNN_contract_name.sql removes or tightens something (a dropped column, constraint or index, a rename, a constraint on columns an older build writes); this one does neither: name it NNNN_name.sql")
	}
}
