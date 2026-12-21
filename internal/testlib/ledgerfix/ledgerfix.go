// Package ledgerfix writes entries of the ledger and of the installation's trail for the tests of their reads: as the owner of the
// database, in months the test chooses, with ids made at the times it chooses, and with sealed private fields, none of which the
// application can write. Each call commits one transaction of its own.
package ledgerfix

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// IDAt is a UUIDv7 made at the millisecond of at, with n in the rest of it, so ids made at one millisecond still grow with n.
func IDAt(at time.Time, n uint32) uuid.UUID {
	ms := at.UnixMilli()
	var id uuid.UUID
	for i := 5; i >= 0; i-- {
		id[i] = byte(ms & 0xff)
		ms >>= 8
	}
	id[6] = 0x70
	id[8] = 0x80
	binary.BigEndian.PutUint32(id[12:], n)
	return id
}

// Entry is one entry of an Organization's ledger to write. The id is made at TxnAt (IDAt), unless ID is given.
type Entry struct {
	ID    uuid.UUID
	N     uint32
	TxnAt time.Time
	// HappenedAt is the writer's time of the entry; zero means TxnAt.
	HappenedAt time.Time
	Kind       string
	Actor      uuid.UUID
	Target     uuid.UUID
	Request    string
	// Facts is the canonical JSON object of the facts; empty means none.
	Facts []byte
	// PrivateCommit is the commitment to the entry's private fields; empty when it has none.
	PrivateCommit []byte
}

// Private is a sealed side row to write for the entry with the id, in the entry's month.
type Private struct {
	ID      uuid.UUID
	TxnAt   time.Time
	Subject uuid.UUID
	Sealed  []byte
}

// Write writes the entries, then the side rows, of the Organization org, in one transaction of the owner bound to it, and
// returns the ids of the entries in the order given.
func Write(t testing.TB, appURL string, org uuid.UUID, entries []Entry, private ...Private) []uuid.UUID {
	t.Helper()
	ids := make([]uuid.UUID, 0, len(entries))
	testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		q := ledgerfixdb.New(tx)
		if err := q.BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		for _, e := range entries {
			id := e.ID
			if id == uuid.Nil {
				id = IDAt(e.TxnAt, e.N)
			}
			ids = append(ids, id)
			if err := q.InsertEntryAt(ctx, insertParams(org, id, e)); err != nil {
				return fmt.Errorf("the entry %d: %w", e.N, err)
			}
		}
		for _, p := range private {
			var subject *uuid.UUID
			if p.Subject != uuid.Nil {
				subject = &p.Subject
			}
			sealed, err := crypt.ParseSealed(p.Sealed)
			if err != nil {
				return fmt.Errorf("the private fields: %w", err)
			}
			if err := q.InsertPrivateAt(ctx, ledgerfixdb.InsertPrivateAtParams{OrgID: org, ID: p.ID, TxnAt: p.TxnAt, SubjectRef: subject, FieldsSealed: sealed}); err != nil {
				return fmt.Errorf("the private fields: %w", err)
			}
		}
		return nil
	})
	return ids
}

func insertParams(org, id uuid.UUID, e Entry) ledgerfixdb.InsertEntryAtParams {
	kind := e.Kind
	if kind == "" {
		kind = "api.call"
	}
	facts := e.Facts
	if len(facts) == 0 {
		facts = []byte("{}")
	}
	actor, target := e.Actor, e.Target
	if actor == uuid.Nil {
		actor = uuid.NewSHA1(org, []byte("actor"))
	}
	if target == uuid.Nil {
		target = org
	}
	p := ledgerfixdb.InsertEntryAtParams{
		OrgID: org, ID: id, TxnAt: e.TxnAt, HappenedAt: e.HappenedAt, Topic: kind, ActorKind: "person", ActorRef: &actor, Via: "session",
		TargetTopic: "organization", TargetID: target, Facts: facts, PrivateCommit: e.PrivateCommit, EntrySum: sum(id),
	}
	if e.Request != "" {
		p.Request = &e.Request
	}
	if p.HappenedAt.IsZero() {
		p.HappenedAt = e.TxnAt
	}
	return p
}

// Bulk is many entries of one Organization written by one statement: the n-th (from 0) recorded at Start plus n Steps, of the
// kinds in turn, each with a new actor, thing and request (random ids, as the server makes request ids) unless one is given.
type Bulk struct {
	Count   int32
	Start   time.Time
	Step    time.Duration
	Kinds   []string
	Actor   uuid.UUID
	Target  uuid.UUID
	Request string
}

// WriteBulk writes the entries of b for the Organization org in one transaction of the owner bound to it: for measurements of the
// cost of writing the ledger and for tests that need a large one.
func WriteBulk(t testing.TB, appURL string, org uuid.UUID, b Bulk) {
	t.Helper()
	kinds := b.Kinds
	if len(kinds) == 0 {
		kinds = []string{"api.call"}
	}
	prefix := func() string { return uuid.NewString()[:24] }
	p := ledgerfixdb.InsertEntriesInBulkParams{
		OrgID: org, StartAt: b.Start, StepUs: b.Step.Microseconds(), Kinds: kinds, Count: b.Count,
		IDPrefix: prefix(), ActorPrefix: prefix(), RequestPrefix: prefix(), TargetPrefix: prefix(), EntrySum: make([]byte, 32),
	}
	if b.Actor != uuid.Nil {
		p.ActorRef = &b.Actor
	}
	if b.Target != uuid.Nil {
		p.TargetID = &b.Target
	}
	if b.Request != "" {
		p.Request = &b.Request
	}
	testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		q := ledgerfixdb.New(tx)
		if err := q.BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		return q.InsertEntriesInBulk(ctx, p)
	})
}

// CellEntry is one entry of the installation's trail to write.
type CellEntry struct {
	N            uint32
	TxnAt        time.Time
	Kind         string
	Operator     uuid.UUID
	Organization uuid.UUID
}

// WriteCell writes entries of the installation's trail, in one transaction of the owner, and returns their ids.
func WriteCell(t testing.TB, appURL string, entries []CellEntry) []uuid.UUID {
	t.Helper()
	ids := make([]uuid.UUID, 0, len(entries))
	testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		q := ledgerfixdb.New(tx)
		for _, e := range entries {
			id := IDAt(e.TxnAt, e.N)
			ids = append(ids, id)
			p := ledgerfixdb.InsertCellEntryAtParams{
				ID: id, TxnAt: e.TxnAt, HappenedAt: e.TxnAt, Cell: "c1", Topic: e.Kind, ActorKind: "system", Facts: []byte("{}"), EntrySum: sum(id),
			}
			if e.Operator != uuid.Nil {
				p.ActorKind, p.OperatorRef = "operator", &e.Operator
			}
			if e.Organization != uuid.Nil {
				p.SubjectOrgID = &e.Organization
			}
			if err := q.InsertCellEntryAt(ctx, p); err != nil {
				return fmt.Errorf("the cell entry %d: %w", e.N, err)
			}
		}
		return nil
	})
	return ids
}

func sum(id uuid.UUID) []byte {
	s := sha256.Sum256(id[:])
	return s[:]
}

// FactsOf returns the facts, as JSON text, of the entries of the topic in the ledgers of the Organizations, read as the owner.
func FactsOf(t testing.TB, appURL string, orgs []uuid.UUID, topic string) []string {
	t.Helper()
	var out []string
	for _, org := range orgs {
		testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
			q := ledgerfixdb.New(tx)
			if err := q.BindOrganization(ctx, org.String()); err != nil {
				return err
			}
			facts, err := q.EntryFacts(ctx, topic)
			out = append(out, facts...)
			return err
		})
	}
	return out
}

// TablesHolding returns the tables, as schema.table, of the database that hold the text in any row, seen as the owner bound to each
// of the Organizations in turn: a search of the whole database for what must be nowhere in it.
func TablesHolding(t testing.TB, appURL string, orgs []uuid.UUID, needle string) []string {
	t.Helper()
	seen := map[string]bool{}
	var out []string
	for _, org := range orgs {
		testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
			q := ledgerfixdb.New(tx)
			if err := q.BindOrganization(ctx, org.String()); err != nil {
				return err
			}
			tables, err := q.BaseTables(ctx)
			if err != nil {
				return err
			}
			for _, name := range tables {
				schema, table, _ := strings.Cut(name, ".")
				text, terr := q.TableText(ctx, ledgerfixdb.TableTextParams{SchemaName: schema, TableName: table})
				if terr != nil {
					return fmt.Errorf("read %s: %w", name, terr)
				}
				if strings.Contains(text, needle) && !seen[name] {
					seen[name] = true
					out = append(out, name)
				}
			}
			return nil
		})
	}
	return out
}
