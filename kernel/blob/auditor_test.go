package blob_test

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// auditRecord is a recorded audit event with the Organization it was recorded for.
type auditRecord struct {
	Org uuid.UUID
	blob.AuditEvent
}

// recordingAuditor is a blob.Auditor that remembers what it is told. Fail, when set, makes it refuse: the change that called it must then
// not happen.
type recordingAuditor struct {
	mu     sync.Mutex
	events []auditRecord
	// Fail, when not nil, is returned instead of recording.
	Fail error
}

// Record implements blob.Auditor. It insists on a transaction: an audit record outside the transaction of the change is the
// thing the part must never do.
func (a *recordingAuditor) Record(_ context.Context, tx tenancy.Tx, org uuid.UUID, e blob.AuditEvent) error {
	if a.Fail != nil {
		return a.Fail
	}
	if tx == nil {
		return errNoTx
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, auditRecord{Org: org, AuditEvent: e})
	return nil
}

// Report implements blob.Reporter: an operational event told outside any transaction.
func (a *recordingAuditor) Report(_ context.Context, org uuid.UUID, e blob.AuditEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, auditRecord{Org: org, AuditEvent: e})
}

// Events are the events so far, in order.
func (a *recordingAuditor) Events() []auditRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]auditRecord(nil), a.events...)
}

// Actions are the actions of the events recorded for one Organization, in order.
func (a *recordingAuditor) Actions(org uuid.UUID) []string {
	var out []string
	for _, e := range a.Events() {
		if e.Org == org {
			out = append(out, e.Action)
		}
	}
	return out
}

// Count is how many events of an action were recorded.
func (a *recordingAuditor) Count(action string) int {
	n := 0
	for _, e := range a.Events() {
		if e.Action == action {
			n++
		}
	}
	return n
}

var errNoTx = errors.New("blobtest: the audit record was written outside a transaction")
