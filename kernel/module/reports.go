package module

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ReportKind is a kind of report a module takes from the modules that need it: something one of them did, which this module keeps in
// tables of its own. The needs of modules form no cycle, so the module that is needed cannot subscribe to a signal of the one that needs
// it; a report is the way in that direction.
type ReportKind struct {
	// Kind is the report's name: the module's name, a dot and lower-case letters, digits, '_' and '-'.
	Kind string
	// Explain says what is reported and what the module does with it.
	Explain string
}

// Taking is what the taker of a report is given to keep it with: the sender's transaction for this one call, the Organization it is bound
// to and the time. It is not the sender's unit, in whose name the taker could record, queue and signal.
type Taking struct {
	Organization uuid.UUID
	Tx           tenancy.Tx
	Now          time.Time
}

// ReportFunc takes a report, in the transaction of the module that sends it. The body is JSON of a type that is the taker's: the kernel does
// not know it, and the taker decodes it strictly. What the function writes exists when the sender's work commits. When it answers an error
// nothing it wrote is kept, and the sender's work fails with it: it answers nil for what is not worth stopping the sender for.
type ReportFunc func(ctx context.Context, t Taking, body json.RawMessage) error

const (
	// MaxReportBody is the most bytes the body of a report has.
	MaxReportBody = 4 << 10
	// ReportTime is how long each statement of a taker may run, and its call a little longer: a report is a row or two.
	ReportTime = 5 * time.Second
)

// ErrReport means a report was not taken: its kind is not one of a module the sender needs, its body is too long or is not JSON, or the unit
// it was sent in is not one the sender can write in.
var ErrReport = errors.New("module: the report is not taken")

// Report binds the function of a report the module declared (Manifest.Reports).
func (k *Kit) Report(kind string, fn ReportFunc) error {
	return bindKind(k, "report", reportKinds(k.declare), kind, fn, fn != nil, k.set.reports)
}

// reportKinds are the names of the reports a manifest declares.
func reportKinds(m Manifest) []string {
	out := make([]string, 0, len(m.Reports))
	for _, r := range m.Reports {
		out = append(out, r.Kind)
	}
	return out
}

// Reports is how a module reports to the modules it needs (Kit.Reports).
type Reports struct {
	set     *Set
	module  string
	allowed map[string]bool
}

// Send gives the report to the module that declared kind, now and in the unit's transaction. The unit must be the sender's own and one that
// writes, and the kind one of a module the sender lists in Needs. When Send fails, what the taker wrote is gone.
func (r *Reports) Send(ctx context.Context, u *work.Unit, kind string, body any) error {
	if r == nil || !r.allowed[kind] {
		return fmt.Errorf("%w: %q is not a report of a module this one needs", ErrReport, kind)
	}
	if err := u.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrReport, err)
	}
	if u.Module() != r.module || u.ReadOnly() {
		return fmt.Errorf("%w: the unit is not one module %s writes in", ErrReport, r.module)
	}
	fn := r.set.reports[kind]
	if fn == nil {
		return fmt.Errorf("%w: %q is not bound", ErrReport, kind)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReport, err)
	}
	if len(raw) > MaxReportBody {
		return fmt.Errorf("%w: the body is %d bytes, more than %d", ErrReport, len(raw), MaxReportBody)
	}
	return tenancy.Lend(ctx, u.Tx(), ReportTime, func(ctx context.Context, lent tenancy.Tx) error {
		return fn(ctx, Taking{Organization: u.Organization(), Tx: lent, Now: u.Now()}, raw)
	})
}

// Reports is how the module reports to the modules it needs.
func (k *Kit) Reports() *Reports { return k.reporter }

// Reports is how a module that started reports to the modules it needs, for the code that composes the server and its tests, which make a
// module's work outside its Start. It is nil for a module that did not start.
func (s *Started) Reports(module string) *Reports { return s.reporters[module] }

// newReports makes the reporter of a module: it may send the reports the modules it needs declared.
func (s *Set) newReports(man Manifest) *Reports {
	return &Reports{set: s, module: man.Name, allowed: s.kindsOfNeeds(man, reportKinds)}
}

func checkReports(m Manifest) error {
	seen := map[string]bool{}
	for _, r := range m.Reports {
		if err := checkDeclared(m.Name, "report", lookupKindName, r.Kind, r.Explain, seen); err != nil {
			return err
		}
	}
	return nil
}

// completeReports refuses a module that left a report it declared without its function.
func (k *Kit) completeReports() error {
	return completeKinds(k.name, "report", reportKinds(k.declare), k.set.reports)
}
