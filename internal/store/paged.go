package store

import (
	"errors"
	"fmt"
	"strings"
)

// Reads that return every row of a table for an Organization (its members, its components, its runners) go through
// rowsScanPaged: on PostgreSQL a bound read is buffered whole, and a statement that returns more than pgpipe allows fails, so
// such a read is made in pages of bounded size (keyset on the order columns, never OFFSET: a row added or removed between two
// pages cannot make one appear twice or go missing), and the whole is bounded too. These are variables only so that a test in
// this package can lower them; nothing else may.
var (
	readPageRows = 1000      // rows one page reads
	readMaxRows  = 1_000_000 // rows one paged read returns, at the most

	// afterReadPage, when set, is called between two pages (after one is read, before the next): a test uses it to commit a
	// write at the moment a reader is part way through.
	afterReadPage func()
)

// ErrTooManyRows says a paged read found more rows than one call may return.
var ErrTooManyRows = errors.New("there are more rows than one call may read")

// pagedRow is the row a paged read hands to its scan: the caller scans the columns it selected, and the order columns that
// follow are scanned here, so that the next page knows where to start.
type pagedRow struct {
	r    Row
	keys []any
}

func (p *pagedRow) Scan(dest ...any) error {
	for i := range p.keys {
		p.keys[i] = new(any)
	}
	return p.r.Scan(append(dest, p.keys...)...)
}

// rowsScanPaged runs "SELECT cols FROM fromWhere" (fromWhere ends in its WHERE condition, with no ORDER BY or LIMIT) and hands
// every row to scan, in the order of the order columns, a page at a time. The order columns together must be unique (add the
// primary key last); each may be followed by " DESC". Past readMaxRows rows it returns ErrTooManyRows.
func rowsScanPaged(q *Q, cols, fromWhere string, args []any, order []string, scan func(Row) error) error {
	names, desc := make([]string, len(order)), make([]bool, len(order))
	for i, o := range order {
		names[i] = strings.TrimSuffix(o, " DESC")
		desc[i] = names[i] != o
	}
	sel := "SELECT " + cols + ", " + strings.Join(names, ", ") + " FROM " + fromWhere
	orderBy := strings.Join(order, ", ")
	var last []any
	total := 0
	for {
		query, qargs := sel, append([]any{}, args...)
		if last != nil {
			// the rows after the last one read: for each column in turn, equal on those before it and beyond it on this one
			var alts []string
			for i := range order {
				var and []string
				for j := 0; j < i; j++ {
					and = append(and, names[j]+" = ?")
					qargs = append(qargs, last[j])
				}
				op := " > ?"
				if desc[i] {
					op = " < ?"
				}
				and = append(and, names[i]+op)
				qargs = append(qargs, last[i])
				alts = append(alts, "("+strings.Join(and, " AND ")+")")
			}
			query += " AND (" + strings.Join(alts, " OR ") + ")"
		}
		query += " ORDER BY " + orderBy + " LIMIT ?"
		qargs = append(qargs, readPageRows)
		n := 0
		pr := &pagedRow{keys: make([]any, len(order))}
		err := rowsScan(q, query, qargs, func(r Row) error {
			pr.r = r
			if err := scan(pr); err != nil {
				return err
			}
			last = last[:0:0]
			for _, k := range pr.keys {
				v := *(k.(*any))
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				last = append(last, v)
			}
			n++
			return nil
		})
		if err != nil {
			return err
		}
		total += n
		if total > readMaxRows {
			return fmt.Errorf("%w: more than %d", ErrTooManyRows, readMaxRows)
		}
		if n < readPageRows {
			return nil
		}
		if afterReadPage != nil {
			afterReadPage()
		}
	}
}
