package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
)

// unreadListed is how many toggle states the line of -check names, and reads of one Organization.
const (
	unreadListed = 20
	unreadRead   = 1000
)

// versionsLine is the line of -check about stored toggle rules that compare with a version no build reads as one any more. They are
// for the Organization to correct; neither they nor a search that does not finish fail the check.
func versionsLine(ctx context.Context, cell *admin.Cell, budget time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var found []string
	count, after, incomplete := 0, uuid.Nil, error(nil)
	for incomplete == nil {
		page, err := cell.Walk(ctx, after, censusOrgPage)
		if err != nil {
			incomplete = err
			break
		}
		for _, o := range page.Items {
			oerr := admin.Operate(ctx, admin.OrgScope(o), tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
				states, err := toggles.UnreadVersions(ctx, tx, o.ID(), unreadRead)
				count += len(states)
				for _, s := range states[:min(len(states), unreadListed-len(found))] {
					found = append(found, o.ID().String()+" "+s)
				}
				return err
			})
			if oerr != nil && !errors.Is(oerr, tenancy.ErrGone) && !errors.Is(oerr, tenancy.ErrNotFound) {
				incomplete = oerr
				break
			}
		}
		if after = page.Next; after == uuid.Nil {
			break
		}
	}
	listed := strings.Join(found, ", ")
	if count > len(found) {
		listed += fmt.Sprintf(", and %d more", count-len(found))
	}
	switch {
	case incomplete != nil:
		return fmt.Sprintf("toggles: scan incomplete, %d stored rules with a version that is not one found so far: %s", count, listed)
	case count == 0:
		return "toggles: no stored rule holds a version that is not one"
	}
	return fmt.Sprintf("toggles: %d stored rules hold a version that is not one, so their clause matches nothing, negated or not; correct them (switching one off needs no correction): %s", count, listed)
}
