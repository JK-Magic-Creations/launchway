// Package notice records a notice queued for an Organization's ledger: it takes the notice from the queue and records it, in the
// name it was queued in, in the transaction of that Organization. It is the one caller of actor.Queued (the rule actor-queued in
// quality/rules.json), so the name of a delivered entry is always the one stored with a queued notice, never one the caller chose.
package notice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ErrKind is a notice of a kind that is not delivered, or whose facts are not of the types the kind declares.
var ErrKind = errors.New("access: a notice of a kind that is not delivered")

// Recorder writes an entry in an Organization's ledger, in its transaction.
type Recorder interface {
	Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error
}

// Deliver takes the notice id from the queue in tx, the transaction of the scope's Organization, and records it there in the name
// it was queued in: an operator's, or else the system's. The facts are read back as the kind declares them, and changed_at says when
// the change was made. A notice already taken, by another server, is not an error: there is nothing left to deliver. kindOf finds
// the declaration of a kind that is delivered.
func Deliver(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, rec Recorder, id uuid.UUID, kindOf func(string) (entry.Spec, bool)) error {
	n, err := accessdb.New(tx).TakeOrgNotice(ctx, id)
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	spec, ok := kindOf(n.Kind)
	if !ok {
		return ErrKind
	}
	facts, err := readFacts(n.Facts, spec)
	if err != nil {
		return err
	}
	facts["changed_at"] = n.CreatedAt
	operator := uuid.Nil
	if n.ActorKind == string(entry.ActorOperator) && n.ActorRef != nil {
		operator = *n.ActorRef
	}
	return rec.Record(actor.Queued(ctx, operator), tx, scope, entry.Entry{Kind: spec.Kind, Target: entry.Ref{Kind: n.TargetKind, ID: n.TargetID}, Facts: facts})
}

// readFacts reads the facts of a notice back as the kind declares them: a whole number as an int64, an id as a uuid.UUID and a time
// as a time.Time, as they were given.
func readFacts(raw []byte, spec entry.Spec) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var facts map[string]any
	if err := d.Decode(&facts); err != nil {
		return nil, err
	}
	for _, f := range spec.Fields {
		if v, ok := facts[f.Name]; ok {
			typed, err := factOf(f.Type, v)
			if err != nil {
				return nil, err
			}
			facts[f.Name] = typed
		}
	}
	return facts, nil
}

// factOf is a fact read back from JSON as the type its kind declares.
func factOf(t entry.FieldType, v any) (any, error) {
	switch t {
	case entry.FieldInt:
		if n, ok := v.(json.Number); ok {
			return n.Int64()
		}
	case entry.FieldUUID:
		if text, ok := v.(string); ok {
			return uuid.Parse(text)
		}
	case entry.FieldTime:
		if text, ok := v.(string); ok {
			return time.Parse(time.RFC3339Nano, text)
		}
	default:
		return v, nil
	}
	return nil, ErrKind
}
