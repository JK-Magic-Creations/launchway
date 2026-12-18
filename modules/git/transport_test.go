package git

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func TestRecordTransportPreservesRefBytesInLedgerOrder(t *testing.T) {
	units, scope := newTransportLedger(t)
	repository := uuid.New()
	const prefix = "refs/heads/"
	// The emoji starts at byte 255, so the old split would cut it after its first byte.
	multibyte := prefix + strings.Repeat("a", 255-len(prefix)) + "😀"
	nonUTF8 := prefix + "z\xff\xc3\x80\xfe"
	longest := prefix + strings.Repeat(strings.Repeat("m", 200)+"/", 5) + strings.Repeat("x", 8)
	ids := [2]string{strings.Repeat("0", 64), strings.Repeat("a", 64)}
	updates := map[string][2]string{nonUTF8: ids, longest: ids, multibyte: ids}
	var h Hosting
	if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		return h.recordTransport(ctx, u, repository, updates)
	}); err != nil {
		t.Fatal(err)
	}
	got := transportLedgerEntries(t, scope)
	want := []string{multibyte, longest, nonUTF8}
	if len(got) != len(want) {
		t.Fatalf("the ledger kept %d entries, want %d", len(got), len(want))
	}
	for i, row := range got {
		if row.Target != target(repository) {
			t.Errorf("entry %d has target %+v", i, row.Target)
		}
		checkTransportRefFacts(t, row, want[i], ids)
	}
}

func checkTransportRefFacts(t *testing.T, row entry.Row, name string, ids [2]string) {
	t.Helper()
	if len(row.Facts) > entry.MaxFactsBytes {
		t.Errorf("canonical facts take %d bytes", len(row.Facts))
	}
	var facts map[string]string
	if err := json.Unmarshal(row.Facts, &facts); err != nil {
		t.Fatal(err)
	}
	if facts["ref_encoding"] != "base64url" || facts["old"] != ids[0] || facts["new"] != ids[1] {
		t.Fatalf("wrong encoding or ids in the recorded facts: %+v", facts)
	}
	var encoded strings.Builder
	wantLen := base64.RawURLEncoding.EncodedLen(len(name))
	for i := range 6 {
		part, ok := facts[fmt.Sprintf("ref_%d", i+1)]
		if n := min(256, max(0, wantLen-i*256)); !ok || len(part) != n {
			t.Fatalf("ref part %d: present %t, length %d, want %d", i+1, ok, len(part), n)
		}
		encoded.WriteString(part)
	}
	got, err := base64.RawURLEncoding.Strict().DecodeString(encoded.String())
	if err != nil || string(got) != name {
		t.Fatalf("decoded ref %q, want %q: %v", got, name, err)
	}
}

func TestRecordTransportRejectsInvalidBatchesBeforeWriting(t *testing.T) {
	units, scope := newTransportLedger(t)
	repository := uuid.New()
	const badName = "git: an acknowledged ref name is outside the recording length bound"
	const badIDs = "git: an acknowledged ref update has invalid object ids"
	old, next := strings.Repeat("0", 40), strings.Repeat("a", 40)
	cases := []struct {
		label, name string
		ids         [2]string
		want        string
	}{
		{"empty name", "", [2]string{old, next}, badName},
		{"long name", "refs/heads/" + strings.Repeat("x", 1014), [2]string{old, next}, badName},
		{"unsupported length", "refs/heads/z", [2]string{old[1:], next[1:]}, badIDs},
		{"mixed lengths", "refs/heads/z", [2]string{old, strings.Repeat("a", 64)}, badIDs},
		{"uppercase old", "refs/heads/z", [2]string{"A" + old[1:], next}, badIDs},
		{"non-hex new", "refs/heads/z", [2]string{old, next[:39] + "g"}, badIDs},
	}
	var h Hosting
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			updates := map[string][2]string{"refs/heads/a": {old, next}, tc.name: tc.ids}
			if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
				err := h.recordTransport(ctx, u, repository, updates)
				if err == nil || err.Error() != tc.want {
					t.Errorf("recordTransport returned %v, want %q", err, tc.want)
				}
				// Commit deliberately so a rollback can't hide a write before validation.
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
	if got := transportLedgerEntries(t, scope); len(got) != 0 {
		t.Fatalf("invalid batches left %d entries", len(got))
	}
}

func newTransportLedger(t *testing.T) (worktest.Units, tenancy.Scope) {
	t.Helper()
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "ref-audit")
	reg := entry.NewRegistry()
	if err := reg.Declare(Name, Module{}.Manifest().Records...); err != nil {
		t.Fatal(err)
	}
	rec, err := records.New(t.Context(), reg, wall.Housekeep(cell), entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	return worktest.Units{Module: Name, Recorder: rec, Checker: wall.Checker(t, cell)}, scope
}

func transportLedgerEntries(t *testing.T, scope tenancy.Scope) []entry.Row {
	t.Helper()
	from, until := records.SearchWindow(time.Now())
	var rows []entry.Row
	if err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		rows, err = records.List(ctx, tx, scope, records.Query{Kind: KindPushRefUpdated, From: from, Until: until})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(rows)
	return rows
}
