package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// CellEntry is one record of the installation's own work: making an Organization, changing its state or its limits, listing,
// sweeping. It is the installation's trail, kept apart from every Organization's ledger, and it holds ids, times, kinds and
// operational facts, never an Organization's content.
type CellEntry struct {
	// At is when it happened on the cell's clock.
	At time.Time
	// Cell is the name of the cell that did the work.
	Cell string
	// Kind names the work: lower-case words joined by dots, such as "organization.create".
	Kind string
	// ActorKind is "system" or "operator".
	ActorKind string
	// OperatorRef is the principal of the operator, when an operator did it.
	OperatorRef uuid.UUID
	// SubjectOrg is the Organization the work is about, the zero id when it is about none.
	SubjectOrg uuid.UUID
	// Facts are operational values only: string, int64 and bool.
	Facts map[string]any
}

// CellRecorder writes the installation's trail in the transaction of the work it records, so the entry exists if and only if
// the change does. The tenancy part holds one; so does the operator part of the jobs.
type CellRecorder interface {
	RecordCell(ctx context.Context, tx data.DBTX, e CellEntry) error
}

// The actor kinds of a cell entry.
const (
	cellActorSystem   = "system"
	cellActorOperator = "operator"
)

// CellSumMagic starts the bytes the sum of a cell entry is taken over.
const CellSumMagic = "LWC1"

const maxCellFactsBytes = 2048

var cellKindGrammar = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){1,4}$`)

// cellWriter is the CellRecorder a Cell has unless it is given another: one INSERT in the caller's transaction.
type cellWriter struct {
	newID func() (uuid.UUID, error)
}

// RecordCell checks the entry, computes its sum and writes it.
func (w cellWriter) RecordCell(ctx context.Context, tx data.DBTX, e CellEntry) error {
	if tx == nil {
		return ErrInvalidCellEntry
	}
	if e.ActorKind == "" {
		e.ActorKind = cellActorSystem
	}
	if len(e.Kind) > 100 || !cellKindGrammar.MatchString(e.Kind) || e.Cell == "" ||
		(e.ActorKind != cellActorSystem && e.ActorKind != cellActorOperator) || (e.ActorKind == cellActorOperator && e.OperatorRef == uuid.Nil) {
		return fmt.Errorf("%w: %q", ErrInvalidCellEntry, e.Kind)
	}
	facts, err := cellFacts(e.Facts)
	if err != nil {
		return err
	}
	id, err := w.newID()
	if err != nil {
		return err
	}
	at := time.UnixMicro(e.At.UnixMicro()).UTC()
	sum, err := CellSum(id, at, e, facts)
	if err != nil {
		return err
	}
	err = tenancydb.New(tx).InsertCellEntry(ctx, tenancydb.InsertCellEntryParams{
		ID: id, HappenedAt: at, Cell: e.Cell, Topic: e.Kind, ActorKind: e.ActorKind,
		OperatorRef: optional(e.OperatorRef), SubjectOrgID: optional(e.SubjectOrg), Facts: facts, EntrySum: sum,
	})
	if IsNoPartition(err) {
		return worded{word: ErrTrailHasNoMonth, cause: err}
	}
	return err
}

// worded is a refusal of the database told in the words of this part: errors.Is matches the word, and the database's error is
// kept and unwrapped, so IsNoPartition answers yes and IsRefusedValue, which leaves a missing partition out, answers no.
type worded struct {
	word  Err
	cause error
}

func (w worded) Error() string { return w.word.Error() + ": " + w.cause.Error() }

// Is matches the word.
func (w worded) Is(target error) bool { return target == w.word }

// Unwrap is the database's error.
func (w worded) Unwrap() error { return w.cause }

func optional(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// cellFacts is the canonical JSON of the facts, which hold strings, integers and booleans only.
func cellFacts(facts map[string]any) ([]byte, error) {
	for k, v := range facts {
		switch v.(type) {
		case string, int64, bool:
		default:
			return nil, fmt.Errorf("%w: the fact %q is a %T", ErrInvalidCellEntry, k, v)
		}
	}
	if facts == nil {
		facts = map[string]any{}
	}
	text, err := canon.Marshal(facts)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCellEntry, err)
	}
	if len(text) > maxCellFactsBytes {
		return nil, fmt.Errorf("%w: the facts take %d bytes", ErrInvalidCellEntry, len(text))
	}
	return text, nil
}

// CellSum is the SHA-256 of the canonical form of a cell entry: CellSumMagic, then each of id, at (microseconds, eight bytes),
// cell, kind, actor kind, operator ref, subject Organization and the canonical facts as a length (four bytes, big-endian) and
// its bytes. An id that is absent is the empty field.
func CellSum(id uuid.UUID, at time.Time, e CellEntry, facts []byte) ([]byte, error) {
	var when bytes.Buffer
	if err := binary.Write(&when, binary.BigEndian, at.UnixMicro()); err != nil {
		return nil, err
	}
	framed, err := canon.Frame(CellSumMagic, id[:], when.Bytes(), []byte(e.Cell), []byte(e.Kind), []byte(e.ActorKind),
		idBytes(e.OperatorRef), idBytes(e.SubjectOrg), facts)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(framed)
	return sum[:], nil
}

func idBytes(id uuid.UUID) []byte {
	if id == uuid.Nil {
		return nil
	}
	return id[:]
}
