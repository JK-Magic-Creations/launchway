package entry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
)

// SumMagic starts the bytes an entry's sum is taken over; the number says which form of the entry it is.
const SumMagic = "LWR1"

// MaxTextBytes is the longest operation or request id an entry keeps.
const MaxTextBytes = 200

// Row is one ledger entry as it is kept: the columns of the table and nothing else. The Recorder makes it from an Entry and
// the context, and the reading side gives it back the same, so one test can compare the two.
type Row struct {
	OrgID uuid.UUID
	ID    uuid.UUID
	// At is when it happened on the writer's clock, to the microsecond, in UTC.
	At time.Time
	// TxnAt is the database's time at the start of the writing transaction, which sorts the entry into its month. The database
	// sets it, so it is zero on a row that has not been written (and on one the test double keeps); the sum does not cover it.
	TxnAt   time.Time
	Kind    Kind
	Outcome Outcome
	Actor   Actor
	// Operation and Request come from the Call; empty means none.
	Operation string
	Request   string
	Target    Ref
	// Facts is the canonical JSON of the facts.
	Facts []byte
	// PrivateCommit is the salted commitment to the entry's private fields (SHA-256 of the salt and their canonical JSON), which
	// are kept sealed in a side row that can be erased without the entry; empty when the entry has none.
	PrivateCommit []byte
	// Sum is the SHA-256 of the canonical entry (see Row.ComputeSum).
	Sum []byte
}

// ComputeSum is the SHA-256 of the canonical form of the entry: SumMagic, then each of the fields below as its length (four
// bytes, big-endian) and its bytes, in this order: org_id, id, at (microseconds since the epoch, eight bytes), kind, outcome,
// actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_kind, target_id, scope_item_id, change_id,
// decision_id, facts (RFC 8785 canonical JSON) and the private commitment. An id or a text that is absent is the empty field
// (not sixteen zero bytes), which no present value can be mistaken for. The scope item, the change and the decision are always
// empty until change control exists, and the private commitment is empty for an entry with no private fields; they are in the
// form already so that the sums written now stay the same when they are filled. An entry of an act made by a delegation has one field
// more, at the end: delegation_ref. Every other entry's form has no such field, so no sum written before it existed changes. That works for one such field only: the
// next field that may be absent needs a new SumMagic, or a form could be read two ways.
func (r Row) ComputeSum() ([]byte, error) {
	var at bytes.Buffer
	if err := binary.Write(&at, binary.BigEndian, r.At.UnixMicro()); err != nil {
		return nil, err
	}
	fields := [][]byte{
		r.OrgID[:], r.ID[:], at.Bytes(),
		[]byte(r.Kind), []byte(r.Outcome.Resolved()),
		[]byte(r.Actor.Kind), optionalID(r.Actor.Ref), optionalID(r.Actor.OnBehalfOf), []byte(r.Actor.Via), optionalID(r.Actor.TokenRef),
		[]byte(r.Operation), []byte(r.Request),
		[]byte(r.Target.Kind), r.Target.ID[:],
		nil, nil, nil, // scope item, change, decision
		r.Facts,
		r.PrivateCommit,
	}
	if r.Actor.Delegation != uuid.Nil {
		fields = append(fields, r.Actor.Delegation[:])
	}
	framed, err := canon.Frame(SumMagic, fields...)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(framed)
	return sum[:], nil
}

// optionalID is the bytes of an id, or nothing for the zero id.
func optionalID(id uuid.UUID) []byte {
	if id == uuid.Nil {
		return nil
	}
	return id[:]
}

// Maker turns an Entry into a Row; both Recorders use it, so what one refuses the other refuses.
type Maker struct {
	// Registry is the catalogue of declared kinds.
	Registry *Registry
	// Clock tells when it happened.
	Clock clock.Clock
	// NewID makes the id of an entry; a UUIDv7 in production.
	NewID func() (uuid.UUID, error)
}

// Row makes the row of e for the Organization org, from the actor and the call in ctx. It refuses what the rules of an entry
// refuse (see the errors of the package); a Row it returns is complete, with its sum.
func (m Maker) Row(ctx context.Context, org uuid.UUID, e Entry) (Row, error) {
	spec, err := m.spec(e)
	if err != nil {
		return Row{}, err
	}
	actor, err := actorOf(ctx)
	if err != nil {
		return Row{}, err
	}
	if err = checkTarget(e); err != nil {
		return Row{}, err
	}
	facts, err := factsOf(spec, e.Facts)
	if err != nil {
		return Row{}, err
	}
	call, _ := CallFrom(ctx)
	if err = checkCall(call); err != nil {
		return Row{}, err
	}
	id, err := m.NewID()
	if err != nil {
		return Row{}, err
	}
	row := Row{
		OrgID: org, ID: id, At: time.UnixMicro(m.Clock.Now().UnixMicro()).UTC(), Kind: e.Kind, Outcome: e.Outcome.Resolved(),
		Actor: actor, Operation: call.Operation, Request: call.Request, Target: e.Target, Facts: facts,
	}
	if row.Sum, err = row.ComputeSum(); err != nil {
		return Row{}, err
	}
	return row, nil
}

// spec finds the declaration of the entry's kind and refuses what the entry may not carry yet.
func (m Maker) spec(e Entry) (Spec, error) {
	m.Registry.Freeze()
	spec, ok := m.Registry.Lookup(e.Kind)
	switch {
	case !ok:
		return Spec{}, fmt.Errorf("%w: %q", ErrUndeclared, e.Kind)
	case len(e.Private) > 0 || e.Subject != uuid.Nil:
		return Spec{}, fmt.Errorf("%w: %s", ErrPrivateNotAvailable, e.Kind)
	case spec.Controlled || e.Change != uuid.Nil || e.Decision != uuid.Nil:
		return Spec{}, fmt.Errorf("%w: %s", ErrControlledNotAvailable, e.Kind)
	case !e.Outcome.Valid():
		return Spec{}, fmt.Errorf("%w: the outcome %q", ErrBadEntry, e.Outcome)
	}
	return spec, nil
}

func checkTarget(e Entry) error {
	if len(e.Target.Kind) > MaxKindLength || !targetGrammar.MatchString(e.Target.Kind) || e.Target.ID == uuid.Nil {
		return fmt.Errorf("%w: the target of %s needs a kind and an id", ErrBadEntry, e.Kind)
	}
	return nil
}

func checkCall(c Call) error {
	for _, s := range []string{c.Operation, c.Request} {
		if len(s) > MaxTextBytes || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return fmt.Errorf("%w: the call is not text of at most %d bytes", ErrBadEntry, MaxTextBytes)
		}
	}
	return nil
}

// actorOf reads the actor from the context and refuses one the ledger cannot hold.
func actorOf(ctx context.Context) (Actor, error) {
	a, ok := ActorFrom(ctx)
	if !ok {
		return Actor{}, ErrNoActor
	}
	known := false
	for _, k := range Actors() {
		known = known || k == a.Kind
	}
	viaKnown := false
	for _, v := range Vias() {
		viaKnown = viaKnown || v == a.Via
	}
	if !known || !viaKnown || (a.Ref == uuid.Nil && a.Kind != ActorSystem) {
		return Actor{}, fmt.Errorf("%w: kind %q via %q", ErrNoActor, a.Kind, a.Via)
	}
	return a, nil
}

// factsOf checks each fact against the declaration and writes them as canonical JSON.
func factsOf(spec Spec, facts map[string]any) ([]byte, error) {
	declared := map[string]Field{}
	for _, f := range spec.Fields {
		declared[f.Name] = f
	}
	out := make(map[string]any, len(facts))
	for name, v := range facts {
		f, ok := declared[name]
		if !ok {
			return nil, fmt.Errorf("%w: %s has no fact %q", ErrNotAllowedField, spec.Kind, name)
		}
		j, err := jsonOf(f, v)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.%s: %w", ErrNotAllowedField, spec.Kind, name, err)
		}
		out[name] = j
	}
	text, err := canon.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(text) > MaxFactsBytes {
		return nil, fmt.Errorf("%w: %s takes %d bytes, at most %d", ErrTooLarge, spec.Kind, len(text), MaxFactsBytes)
	}
	return text, nil
}

// TimeLayout is how a time fact is written: RFC 3339, UTC, to the microsecond (what the database keeps).
const TimeLayout = "2006-01-02T15:04:05.000000Z"

// jsonOf checks one value against its field and gives the value the canonical JSON has for it.
func jsonOf(f Field, v any) (any, error) {
	switch f.Type {
	case FieldString:
		return stringFact(f, v)
	case FieldInt:
		return intFact(v)
	case FieldBool:
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("a bool is wanted, not %T", v)
		}
		return b, nil
	case FieldUUID:
		u, ok := v.(uuid.UUID)
		if !ok || u == uuid.Nil {
			return nil, fmt.Errorf("a uuid.UUID that is not zero is wanted, not %T", v)
		}
		return u.String(), nil
	case FieldTime:
		t, ok := v.(time.Time)
		if !ok || t.IsZero() {
			return nil, fmt.Errorf("a time.Time that is not zero is wanted, not %T", v)
		}
		return t.UTC().Format(TimeLayout), nil
	}
	return nil, fmt.Errorf("the fact has the type %q", f.Type)
}

func stringFact(f Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("a string is wanted, not %T", v)
	}
	limit := f.Max
	if limit == 0 {
		limit = DefaultStringMax
	}
	if len(s) > limit || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return nil, fmt.Errorf("text of at most %d bytes, valid UTF-8, without a zero byte", limit)
	}
	return s, nil
}

func intFact(v any) (any, error) {
	n, ok := v.(int64)
	if !ok || n > canon.MaxSafeInteger || n < -canon.MaxSafeInteger {
		return nil, fmt.Errorf("an int64 within 2^53 is wanted, not %T %v", v, v)
	}
	return n, nil
}
