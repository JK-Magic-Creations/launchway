package inventory

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// walked is what the walk of an index found: the places that matched every filter, in order, and, when the walk stopped at its budget
// with a short page, the cursor after the last entry it looked at, whether that matched or not.
type walked struct {
	found  []driven
	resume []string
}

// runDriver walks the index of the kind the driver names, one page after the position of the query and looking at no more than the
// scan budget, with the other filters probed by the index of their own kind: one statement, whose branch for another kind reads
// nothing. The filter the driver walks is not probed again: its flag is sent as false (the Product and the owner), or the statement
// skips the probe of the kind it walks. The statement returns the matches and, after them, the last entry looked at; the page is
// short because of the budget when that entry is the last the budget allows and the matches do not fill the page.
func runDriver(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, d driver, query ProjectQuery) (walked, error) {
	budget := d.scan
	rows, err := q.ListBy(ctx, inventorydb.ListByParams{
		OrgID: org, Driver: d.kind, AfterPath: []byte(query.AfterPath), AfterID: afterID(query), RowLimit: bound32(int64(query.Limit)), ScanLimit: bound32(int64(budget)),
		HasProduct: d.product != uuid.Nil && d.kind != kindProduct, ProductID: ref(d.product),
		HasOwner: d.owner != uuid.Nil && d.kind != kindOwner, OwnerID: ref(d.owner),
		Tag: d.tag, Starred: d.starred, MemberID: d.who, HasIdentifier: d.hasIdentifier, SchemeID: d.scheme, IdentifierValue: d.identifierValue,
		HasField: d.hasField, DefinitionID: d.definition, FieldValue: d.fieldValue, Term1: d.term1, Term2: d.term2, Term3: d.term3,
	})
	if err != nil || len(rows) == 0 {
		return walked{}, err
	}
	var out walked
	for _, r := range rows {
		if r.Matched {
			out.found = append(out.found, driven{ProjectID: r.ProjectID, Path: string(r.Path)})
		}
	}
	if last := rows[len(rows)-1]; len(out.found) < query.Limit && int(last.Scanned) >= budget {
		out.resume = cursorOf(driven{ProjectID: last.ProjectID, Path: string(last.Path)})
	}
	return out, nil
}
