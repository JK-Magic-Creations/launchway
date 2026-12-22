package jobs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// wantNames is every exported name this package may have: what a module uses, and nothing of the operator's. A name added here is
// a design decision: it puts that name in the hands of every module.
func wantNames() []string {
	return []string{
		"DedupKey", "Delay", "Fenced", "MaxAttempts", "PayloadVersion", "Priority", "RetryDelay", "RunAt", "Timeout", "QueueOf", "RegistryOf",
		"DefaultLongTimeout", "DefaultTxTimeout", "MaxHandBacks", "MaxLongTimeout", "MaxPayloadBytes", "MaxTxTimeout", "MinPeriod", "RecordTimeout",
		"ErrDuplicateName", "ErrInvalid", "ErrLeaseLost", "ErrNotPeriodic", "ErrPayloadTooLarge", "ErrSealed", "ErrStopSchedule", "ErrUnknownKind", "ErrWrongOrganization",
		"Err", "Handler", "JobID", "KindOptions", "Lease", "LongHandler", "Option", "Queue", "Record", "Registry", "Stats", "Stuck",
		"Queue.Cancel", "Queue.Enqueue", "Queue.EnqueueMany", "Queue.Units", "Units", "Units.EnqueueFor", "EnqueueSubscriber", "Late", "Late.Set", "Late.Units", "ErrNoQueue", "ErrQueueSet", "Queue.Retry", "Queue.Stats", "Queue.Stuck", "Queue.Subscribe", "Queue.Unsubscribe",
		"Registry.EveryOrganization", "Registry.EveryOrganizationAt", "Registry.Register", "Registry.RegisterLong",
	}
}

// exportedNames are the exported names of the package's own files, methods as Type.Method.
func exportedNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, e.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		for _, d := range f.Decls {
			out = append(out, declNames(d)...)
		}
	}
	slices.Sort(out)
	return out
}

func declNames(d ast.Decl) []string {
	var out []string
	switch d := d.(type) {
	case *ast.FuncDecl:
		if !d.Name.IsExported() {
			return nil
		}
		if d.Recv == nil {
			return []string{d.Name.Name}
		}
		recv := d.Recv.List[0].Type
		if star, ok := recv.(*ast.StarExpr); ok {
			recv = star.X
		}
		if id, ok := recv.(*ast.Ident); ok && id.IsExported() {
			out = append(out, id.Name+"."+d.Name.Name)
		}
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() {
					out = append(out, s.Name.Name)
				}
			case *ast.ValueSpec:
				for _, n := range s.Names {
					if n.IsExported() {
						out = append(out, n.Name)
					}
				}
			}
		}
	}
	return out
}

// Nothing of the operator's is among the names a module can reach here: not starting or stopping the queue, not a schedule or a
// singleton of the whole cell, not the sweep, not the counts of the cell.
func TestThisPartNamesNothingOfTheOperators(t *testing.T) {
	got, want := exportedNames(t), wantNames()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the exported names are %v, pinned %v: a change here is a design decision", got, want)
	}
	for _, name := range got {
		for _, banned := range []string{"Start", "Stop", "Every", "Singleton", "SweepDeletions", "OperatorView", "NewQueue", "NewRegistry", "Config", "Observer", "Running"} {
			if name == banned || strings.HasSuffix(name, "."+banned) {
				t.Errorf("%s is the operator's", name)
			}
		}
	}
}
