package faces_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// The command line and the tools of an agent are equal faces of one contract: every operation has a command and a tool, or the
// contract says why it has not. The reasons are declared in the contract (the safety decision, the passkey, the credential it issues,
// x-launchway-session, x-launchway-mcp) and worded by the two rules of this package; this test keeps no list of its own.
func TestEveryOperationHasACommandAndAToolOrSaysWhyNot(t *testing.T) {
	cat := catalog(t)
	noCommand, noTool := map[string]string{}, map[string]string{}
	for _, s := range cat.Skipped {
		noCommand[s.OperationID] = s.Reason
	}
	for _, s := range cat.AgentSkipped {
		noTool[s.OperationID] = s.Reason
	}
	for _, op := range cat.Document().Operations() {
		why, skipped := noCommand[op.ID]
		_, has := cat.Lookup(areaOf(cat, op.ID))
		switch {
		case !has && (!skipped || why == "" || why == faces.Unexplained):
			t.Errorf("%s has no command and no tool, and the contract declares no reason: let it take a token (x-launchway-bearer: true), or say why not (x-launchway-session)", op.ID)
		case has && faces.AgentIneligible(op) != "" && noTool[op.ID] == "":
			t.Errorf("%s has no tool and the catalog gives no reason", op.ID)
		}
	}
}
