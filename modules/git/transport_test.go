package git

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// sentSignals keeps the signals the record of a push sent.
type sentSignals struct{ refs []string }

func (s *sentSignals) Send(_ context.Context, _ *work.Unit, _ string, _ uuid.UUID, payload any) error {
	if ev, ok := payload.(RefUpdatedSignal); ok {
		s.refs = append(s.refs, ev.Ref)
	}
	return nil
}

func TestRecordTransportPreservesRefBytesInLedgerOrder(t *testing.T) {
	units, rec, scope := newTransportLedger(t)
	repository := uuid.New()
	const prefix = "refs/heads/"
	// The emoji starts at byte 255, so the old split would cut it after its first byte.
	multibyte := prefix + strings.Repeat("a", 255-len(prefix)) + "😀"
	nonUTF8 := prefix + "z\xff\xc3\x80\xfe"
	longest := prefix + strings.Repeat(strings.Repeat("m", 200)+"/", 5) + strings.Repeat("x", 8)
	ids := [2]string{strings.Repeat("0", 64), strings.Repeat("a", 64)}
	updates := map[string]api.RefUpdate{nonUTF8: upd(ids), longest: upd(ids), multibyte: upd(ids)}
	sent := &sentSignals{}
	h := Hosting{signals: sent}
	if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		return h.recordTransport(ctx, u, repository, updates)
	}); err != nil {
		t.Fatal(err)
	}
	got := transportLedgerEntries(rec)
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
	// A branch that exists already is moved, and then deleted: each is recorded with its name's bytes, and a name that is not text is told to
	// no one (no filter a person writes names it) and is asked after of no pull request.
	moved := [2]string{strings.Repeat("a", 64), strings.Repeat("b", 64)}
	gone := [2]string{strings.Repeat("b", 64), strings.Repeat("0", 64)}
	for _, step := range [][2]string{moved, gone} {
		if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
			return h.recordTransport(ctx, u, repository, map[string]api.RefUpdate{nonUTF8: upd(step)})
		}); err != nil {
			t.Fatalf("the push of %q from %s to %s: %v", nonUTF8, step[0][:4], step[1][:4], err)
		}
	}
	rows := transportLedgerEntries(rec)
	if len(rows) != len(want)+2 {
		t.Fatalf("the ledger kept %d entries, want %d", len(rows), len(want)+2)
	}
	checkTransportRefFacts(t, rows[len(want)], nonUTF8, moved)
	checkTransportRefFacts(t, rows[len(want)+1], nonUTF8, gone)
	if len(sent.refs) != 2 || !slices.Contains(sent.refs, multibyte) || !slices.Contains(sent.refs, longest) {
		t.Errorf("the refs that were told: %q, want the two that are text", sent.refs)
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
	units, rec, scope := newTransportLedger(t)
	repository := uuid.New()
	badName, badIDs := errTransportRefName, errTransportObjectIDs
	old, next := strings.Repeat("0", 40), strings.Repeat("a", 40)
	cases := []struct {
		label, name string
		ids         [2]string
		want        error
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
			updates := map[string]api.RefUpdate{"refs/heads/a": {Old: old, New: next}, tc.name: upd(tc.ids)}
			if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
				err := h.recordTransport(ctx, u, repository, updates)
				if !errors.Is(err, tc.want) {
					t.Errorf("recordTransport returned %v, want %v", err, tc.want)
				}
				// Commit deliberately so a rollback can't hide a write before validation.
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
	if got := transportLedgerEntries(rec); len(got) != 0 {
		t.Fatalf("invalid batches left %d entries", len(got))
	}
}

func newTransportLedger(t *testing.T) (worktest.Units, *recordtest.MemoryRecorder, tenancy.Scope) {
	t.Helper()
	man := Module{}.Manifest()
	cell, _ := wall.NewCellAt(t, wall.SourceOf(Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "ref-audit")
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(Name, man.Records...); err != nil {
		t.Fatal(err)
	}
	return worktest.Units{Module: Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)}, rec, scope
}

// transportLedgerEntries are the push entries the committed units recorded, in the order they were recorded.
func transportLedgerEntries(rec *recordtest.MemoryRecorder) []entry.Row {
	var rows []entry.Row
	for _, row := range rec.Entries() {
		if row.Kind == KindPushRefUpdated {
			rows = append(rows, row)
		}
	}
	return rows
}

// upd is the update of a ref from the first object id to the second.
func upd(ids [2]string) api.RefUpdate { return api.RefUpdate{Old: ids[0], New: ids[1]} }
