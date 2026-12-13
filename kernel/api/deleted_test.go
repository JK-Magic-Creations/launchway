package api_test

import (
	"context"
	"encoding/xml"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The API part takes no part of its own in the deletion of an Organization: its one table is walled and has the scope column, so
// the sweep erases its rows with the rest. A deleted Organization keeps no idempotency key, answered or not, and the keys of
// another Organization stay.
func TestADeletedOrganizationKeepsNoIdempotencyKey(t *testing.T) {
	keys := crypttest.New(t)
	cell, appURL := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	scopes := map[string]tenancy.Scope{}
	for _, slug := range []string{"leaving", "staying"} {
		org, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		scope := admin.OrgScope(org)
		crypttest.Provision(t, keys, scope)
		scopes[slug] = scope
		inOrg(t, scope, false, func(ctx context.Context, q *apidb.Queries) error {
			for _, key := range []string{"answered", "unanswered"} {
				id, err := q.ClaimKey(ctx, apidb.ClaimKeyParams{
					OrgID: org.ID(), ID: uuid.Must(uuid.NewV7()), PrincipalRef: uuid.NewSHA1(org.ID(), []byte(key)), IdemKey: key, Operation: "op",
					Now: now, ExpiresAt: now.Add(time.Hour),
				})
				if err != nil || key == "unanswered" {
					return err
				}
				if err = q.CompleteKey(ctx, apidb.CompleteKeyParams{OrgID: org.ID(), ID: id, Status: 201, AnswerSealed: crypttest.Envelope()}); err != nil {
					return err
				}
			}
			return nil
		})
	}
	gone := scopes["leaving"].Organization().ID()
	if _, err := cell.BeginDeletion(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	for {
		res, err := cell.Sweep(t.Context(), gone, admin.SweepOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Done {
			break
		}
	}
	owner := testlib.OwnerAccessTo(t.Context(), t, appURL)
	if got := keyRows(t, owner, gone); got != "[]" {
		t.Errorf("the deleted Organization still holds idempotency keys: %s", got)
	}
	if got := keyRows(t, owner, scopes["staying"].Organization().ID()); got == "[]" {
		t.Error("the deletion of one Organization took another's keys")
	}
}

// keyRows is every idempotency key of an Organization, read as the owner login bound to it, as one JSON array.
func keyRows(t *testing.T, owner *testlib.OwnerAccess, org uuid.UUID) string {
	t.Helper()
	var doc string
	err := owner.Try(t.Context(), func(ctx context.Context, tx tenancy.Tx) (err error) {
		if err = walldb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		doc, err = walldb.New(tx).DumpTable(ctx, walldb.DumpTableParams{SchemaName: "kernel", TableName: "idempotency_keys"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var row struct {
		Dump string `xml:"dump"`
	}
	if err = xml.Unmarshal([]byte(doc), &row); err != nil {
		t.Fatal(err)
	}
	return row.Dump
}
