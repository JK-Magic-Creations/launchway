package inventory

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// runDriver walks the index of the kind the driver names, one page after the position of the query, with the other filters probed by
// the index of their own kind: one statement, whose branch for another kind reads nothing. The filter the driver walks is not probed
// again: its flag is sent as false (the Product and the owner), or the statement skips the probe of the kind it walks.
func runDriver(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, d driver, query ProjectQuery) ([]driven, error) {
	rows, err := q.ListBy(ctx, inventorydb.ListByParams{
		OrgID: org, Driver: d.kind, AfterPath: []byte(query.AfterPath), AfterID: afterID(query), RowLimit: bound32(int64(query.Limit)),
		HasProduct: d.product != uuid.Nil && d.kind != kindProduct, ProductID: ref(d.product),
		HasOwner: d.owner != uuid.Nil && d.kind != kindOwner, OwnerID: ref(d.owner),
		Tag: d.tag, Starred: d.starred, MemberID: d.who, HasIdentifier: d.hasIdentifier, SchemeID: d.scheme, IdentifierValue: d.identifierValue,
		HasField: d.hasField, DefinitionID: d.definition, FieldValue: d.fieldValue, Term1: d.term1, Term2: d.term2, Term3: d.term3,
	})
	return mapRows(rows, func(r inventorydb.ListByRow) driven { return driven{ProjectID: r.ProjectID, Path: string(r.Path)} }), err
}
