package store

import (
	"fmt"
	"strings"
)

// grantsOf reads who has which privilege on each of the tables (PostgreSQL), so that the contraction, which drops and
// creates them again, can give back what the drop took away: the application connects as a role that was granted on the
// tables, and a rebuilt table has no grants.
func grantsOf(q Querier, tables []string) ([]string, error) {
	rows, err := q.Query(`SELECT c.relname, CASE WHEN a.grantee = 0 THEN 'PUBLIC' ELSE quote_ident(r.rolname) END, a.privilege_type
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = current_schema()
		CROSS JOIN LATERAL aclexplode(c.relacl) a
		LEFT JOIN pg_roles r ON r.oid = a.grantee
		WHERE c.relkind = 'r' AND c.relacl IS NOT NULL AND c.relname IN (`+placeholders(len(tables))+`)
		AND a.grantee <> c.relowner`, anys(tables)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var table, grantee, priv string
		if err := rows.Scan(&table, &grantee, &priv); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("GRANT %s ON %s TO %s", priv, table, grantee))
	}
	return out, rows.Err()
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// regrant gives the privileges back.
func regrant(q Querier, grants []string) error {
	for _, g := range grants {
		if _, err := q.Exec(g); err != nil {
			return fmt.Errorf("giving back a privilege the rebuilt table lost (%s): %w", g, err)
		}
	}
	return nil
}
