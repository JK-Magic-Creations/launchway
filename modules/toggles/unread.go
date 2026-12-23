package toggles

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

// UnreadVersions names, for the operator's report, the stored states of the Organization with a rule that compares with a version
// that is not read as one: an earlier build accepted it, and the clause that holds it now matches nothing,
// negated or not. In the transaction of the
// call, at most limit states.
func UnreadVersions(ctx context.Context, tx tenancy.Tx, org uuid.UUID, limit int32) ([]string, error) {
	rows, err := togglesdb.New(tx).StatesThatCompareVersions(ctx, togglesdb.StatesThatCompareVersionsParams{OrgID: org, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		var s eval.State
		if err := json.Unmarshal(r.Body, &s); err != nil {
			return nil, err
		}
		if eval.HoldsUnreadVersion(s) {
			out = append(out, fmt.Sprintf("%s in %s", r.Key, r.Environment))
		}
	}
	return out, nil
}
