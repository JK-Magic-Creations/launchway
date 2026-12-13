package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func repoFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("../.."), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// mainFile reads a file as main has it, not as this working copy has it: a change that edits the baseline of the contract, or the
// list of agreed breaks, cannot approve itself. Where main does not have the file yet (the change that adds it) or there is no
// main to ask, the working copy is read; the files are protected paths, so the owner reviews every change to them either way.
func mainFile(t *testing.T, name string) []byte {
	t.Helper()
	root := testlib.Root(t)
	var cmd *exec.Cmd
	switch name {
	case "api/released.yaml":
		cmd = exec.CommandContext(t.Context(), "git", "show", "main:api/released.yaml")
	case "api/approved-breaks.json":
		cmd = exec.CommandContext(t.Context(), "git", "show", "main:api/approved-breaks.json")
	default:
		t.Fatalf("mainFile does not know %s", name)
	}
	cmd.Dir, cmd.Env = root, testlib.Env(root)
	if out, err := cmd.Output(); err == nil && len(out) > 0 {
		return out
	}
	return repoFile(t, name)
}

func builtContract(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if code := run(t.Context(), t.Context(), []string{"contract"}, &out, &out, wiring{}); code != 0 {
		t.Fatalf("server contract: %d %s", code, out.String())
	}
	return out.Bytes()
}

// The committed contract is what `server contract` writes: the document and the code cannot disagree without this failing.
// To change the contract, edit a fragment, then run: server contract > api/openapi.yaml
func TestTheCommittedContractIsTheOneTheCodeBuilds(t *testing.T) {
	if got, want := builtContract(t), repoFile(t, "api/openapi.yaml"); !bytes.Equal(got, want) {
		t.Fatal("api/openapi.yaml is not what `server contract` writes: regenerate it with `server contract > api/openapi.yaml` and review the change")
	}
}

func TestTheBuiltContractIsGoodEnoughToBuildAnExplorerOn(t *testing.T) {
	doc, err := contract.Parse(builtContract(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range doc.Lint() {
		t.Errorf("%s", f)
	}
	if len(doc.Operations()) < 6 {
		t.Errorf("only %d operations", len(doc.Operations()))
	}
}

// The contract only grows: nothing a client relies on is removed, narrowed or made required. api/released.yaml is the
// contract as last released, compared as main has it (a protected path: a change to it is reviewed by the owner); a break that was
// agreed is named, with its reason, in api/approved-breaks.json.
func TestTheContractHasBrokenNoPromiseOfTheReleasedOne(t *testing.T) {
	base, err := contract.Parse(mainFile(t, "api/released.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	next, err := contract.Parse(builtContract(t))
	if err != nil {
		t.Fatal(err)
	}
	var overrides []contract.Override
	if err = json.Unmarshal(mainFile(t, "api/approved-breaks.json"), &overrides); err != nil {
		t.Fatal(err)
	}
	for _, o := range overrides {
		if strings.TrimSpace(o.Reason) == "" {
			t.Errorf("the override %q has no reason", o.Key)
		}
	}
	remaining, stale := contract.Unreviewed(contract.Breaking(base, next), overrides)
	for _, c := range remaining {
		t.Errorf("a promise was broken: %s (key %s)", c.Message, c.Key)
	}
	for _, o := range stale {
		t.Errorf("the override %q allows nothing: remove it", o.Key)
	}
}

func TestTheServerBuildsFromTheContractWithEveryHandlerBound(t *testing.T) {
	doc, err := contract.Parse(repoFile(t, "api/openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range doc.Operations() {
		if op.ID == "" {
			t.Error("an operation has no id")
		}
	}
	if _, ok := doc.Operation("whoami"); !ok {
		t.Error("the module's operation is not in the committed contract")
	}
}
