package judging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/export"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/toolchain"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

// runSpec is one run of gates: the tree they run over, the gates, and what the judge checks after each one.
type runSpec struct {
	entries   []export.Entry
	gates     []string
	own       bool
	tools     string // the tool store of the run: main's when ""
	expected  []gate.Expected
	reference string
}

// after names what a gate changed of what the judge runs with, or returns "".
func (j *judgement) after(context.Context) string {
	if err := toolchain.Check(j.setup.goroot, j.setup.pin); err != nil {
		return "a run changed the Go toolchain the judge runs with: no verdict can be trusted"
	}
	if sum, err := toolchain.TreeHash(j.setup.store); err != nil || sum != j.setup.storeHash {
		return "a gate tool changed while the gates ran"
	}
	return ""
}

// needsDatabase says whether a tree has tests that need a server (it holds the script that starts one on a laptop).
func needsDatabase(entries []export.Entry) bool {
	return slices.ContainsFunc(entries, func(e export.Entry) bool { return e.Path == "scripts/ci/test-postgres.sh" })
}

// runGates runs the gates, each in a fresh sandbox over a fresh export, printing each one's output, and stops after
// the first one that changed something the judge trusts. A run whose tree has database tests gets a server of its
// own, stopped when the run ends.
func (j *judgement) runGates(ctx context.Context, s runSpec) (results []gate.Result, err error) {
	tools := s.tools
	if tools == "" {
		tools = j.setup.store
	}
	r := &gate.Runner{
		Sandbox: j.sb, Tree: j.tree(s.entries), ModFiles: j.tree(j.modFiles()), Work: j.work,
		Layout: gate.Layout{GoRoot: j.setup.goroot, Tools: tools, BuildWarm: j.setup.warm, Modules: j.setup.modules,
			Objects: j.repo.Objects(), Proxy: j.c.Proxy, NetworkEnv: j.c.NetworkEnv, Limits: j.c.GateLimits},
		Env: []string{"JUDGE_COMMIT=" + j.head}, Expected: s.expected, Reference: s.reference, OwnTools: s.own, After: j.after,
	}
	if s.reference != "" {
		r.Protected = j.prot
	}
	base := r.Env
	var srv database.Server
	if needsDatabase(s.entries) {
		dir, err := os.MkdirTemp(j.scratch, "db.")
		if err != nil {
			return nil, err
		}
		pin, err := j.databasePin(ctx, s.entries)
		if err != nil {
			return nil, err
		}
		var stop func(context.Context) error
		if srv, stop, err = j.d.database(j.sb, pin).Start(ctx, dir, gate.DatabaseIn); err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, stop(j.d.stopCtx)) }()
		r.Layout.Database = srv.Socket
	}
	gates := s.gates
	if len(gates) == 0 {
		gates = []string{"check"}
	}
	for _, g := range gates {
		j.o.out.Println("== " + verdict.Safe(g))
		r.Env = append(slices.Clone(base), databaseEnv(srv)...)
		res, err := r.Gate(ctx, g)
		if err != nil {
			return results, err
		}
		j.o.lines(res.Output)
		results = append(results, res)
		if res.Integrity() {
			break
		}
		if ended := serverEnded(srv); ended != nil {
			results = append(results, *ended)
			j.o.lines(ended.Output)
			break
		}
	}
	return results, nil
}

// serverEnded is a failed result for a run whose database server ended while its gates ran (past a limit, or for
// any other reason), or nil.
func serverEnded(srv database.Server) *gate.Result {
	if srv.Running == nil || srv.Running.Err() == nil {
		return nil
	}
	return &gate.Result{Gate: "the run's database server", Status: 1, Output: []byte("judge: " + report.Text(context.Cause(srv.Running)) + "\n")}
}

// integrity is the reason for an integrity failure of a gate's result, or "".
func integrity(res gate.Result) string {
	switch {
	case res.Touched != "":
		return "the gates changed a protected path while they ran: " + res.Touched + " (after gate " + res.Gate + ")"
	case res.Modules != "":
		return "the module cache no longer verifies against go.sum after gate " + res.Gate + " ran: " + res.Modules
	}
	return res.Other
}

// verdictRun runs the base's gates over the base's protected files and the change's other files.
func (j *judgement) verdictRun(ctx context.Context) error {
	if j.bootstrap || !j.outcome.Verdict {
		return nil
	}
	baseProt, _ := verdict.Split(j.baseAll, j.prot)
	_, headOther := verdict.Split(j.headAll, j.prot)
	reference := filepath.Join(j.state, "reference")
	if err := j.repo.Export(ctx, reference, baseProt, nil); err != nil {
		return err
	}
	expected := make([]gate.Expected, 0, len(baseProt))
	for _, e := range baseProt {
		expected = append(expected, gate.Expected{Path: e.Path, Mode: e.Mode})
	}
	j.o.say("verdict: the gates of " + verdict.Safe(j.c.BaseRef) + " run over its protected files and the change's others")
	results, err := j.runGates(ctx, runSpec{entries: slices.Concat(headOther, baseProt), gates: j.setup.gates, expected: expected, reference: reference})
	if err != nil {
		return err
	}
	for _, res := range results {
		if why := integrity(res); why != "" {
			j.outcome.Verdict, j.outcome.FailKind, j.outcome.Reason = false, verdict.Integrity, why
			return nil
		}
		if res.Failed() {
			j.report = append(j.report, res)
		}
	}
	if len(j.report) > 0 {
		j.outcome.Verdict, j.outcome.FailKind, j.outcome.Reason = false, verdict.Gates, "the gates of the base failed"
	}
	return nil
}

// ownRun runs the change's own gates over its own tree, with a writable copy of the tools, when a protected path
// changed (and the verdict run found nothing wrong with the run itself) or in the bootstrap.
func (j *judgement) ownRun(ctx context.Context) error {
	if j.bootstrap || len(j.changed) > 0 {
		j.o.say("the change touches the protected set:")
		j.o.lines([]byte(joinLines(j.changed)))
	}
	if !j.bootstrap && (len(j.changed) == 0 || j.outcome.FailKind == verdict.Integrity) {
		return nil
	}
	gates, store, err := j.ownGates(ctx)
	if err != nil || store == "" {
		return err
	}
	j.o.say("the change's own gates (information, but they must pass too):")
	results, err := j.runGates(ctx, runSpec{entries: j.headAll, gates: gates, own: true, tools: store})
	if err != nil {
		return err
	}
	j.outcome.Own = verdict.OwnPass
	for _, res := range results {
		if res.Failed() || res.Integrity() {
			j.outcome.Own = verdict.OwnFail
		}
		if res.Other != "" && !j.bootstrap {
			j.outcome.Verdict, j.outcome.FailKind, j.outcome.Reason = false, verdict.Integrity, res.Other+" (the change's own gates)"
		}
	}
	return nil
}

// ownGates are the gates of the change's own run and the tool store it runs with: in the bootstrap main's (the
// change's, then), otherwise the change's list, read with the tools of its own pins. A change whose own tools could not
// be made has no store (""), and its own run has failed.
func (j *judgement) ownGates(ctx context.Context) ([]string, string, error) {
	if j.bootstrap {
		return j.setup.gates, j.setup.store, nil
	}
	store, err := j.ownTools(ctx)
	if step, ok := errors.AsType[*gate.StepError](err); ok {
		j.o.say("the change's own tools could not be made:")
		j.o.lines(tail(step.Output, 40))
		j.outcome.Own = verdict.OwnFail
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	gates, err := j.trusted(j.tree(j.headAll)).Gates(ctx, store, false)
	return gates, store, err
}

// compare runs the comparison of the protected files over fresh exports of the two trees: information only.
func (j *judgement) compare(ctx context.Context) error {
	j.view.Compare = verdict.ComparisonText{Status: verdict.NotCompared}
	if j.bootstrap || len(j.changed) == 0 || j.outcome.FailKind == verdict.Integrity {
		return nil
	}
	baseProt, _ := verdict.Split(j.baseAll, j.prot)
	headProt, _ := verdict.Split(j.headAll, j.prot)
	dirs := [2]string{filepath.Join(j.state, "cmp-base"), filepath.Join(j.state, "cmp-head")}
	for i, entries := range [][]export.Entry{baseProt, headProt} {
		if err := j.repo.Export(ctx, dirs[i], entries, nil); err != nil {
			return err
		}
	}
	ct := verdict.Compare(dirs[0], dirs[1])
	ct.BeyondDocs = slices.ContainsFunc(j.changed, func(c string) bool { return c != "docs/gates.md" })
	j.view.Compare = ct
	j.outcome.Compared = ct.Status
	return nil
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}

// databaseEnv names the run's server to every gate, on its socket.
func databaseEnv(srv database.Server) []string {
	if srv.URL == "" {
		return nil
	}
	return []string{"LAUNCHWAY_TEST_POSTGRES=" + srv.URL}
}

// databasePin is the pin of the run's database server, read from the run's tree through its Git objects.
func (j *judgement) databasePin(ctx context.Context, entries []export.Entry) (database.Pin, error) {
	i := slices.IndexFunc(entries, func(e export.Entry) bool { return e.Path == database.PinFile })
	if i < 0 {
		return database.Pin{}, errors.New("the tree has database tests but no " + database.PinFile + " to pin the server")
	}
	b, err := j.repo.Blob(ctx, entries[i].Object)
	if err != nil {
		return database.Pin{}, err
	}
	platform, err := toolchain.Platform()
	if err != nil {
		return database.Pin{}, err
	}
	return database.PinFor(b, platform)
}
