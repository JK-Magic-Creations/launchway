package faces_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// The command line and the tools of an agent are equal faces of one contract: every operation has a command, or the contract says why
// it has not. The reasons are declared in the contract (the passkey, the credential it issues, x-launchway-session, x-launchway-mcp)
// and worded by the rules of this package. An operation with a command and no tool is listed with its reason by the same rules.
func TestEveryOperationHasACommandOrSaysWhyNot(t *testing.T) {
	cat := catalog(t)
	noCommand := map[string]string{}
	for _, s := range cat.Skipped {
		noCommand[s.OperationID] = s.Reason
	}
	for _, op := range cat.Document().Operations() {
		why, skipped := noCommand[op.ID]
		_, has := cat.Lookup(areaOf(cat, op.ID))
		if !has && (!skipped || why == "" || why == faces.Unexplained) {
			t.Errorf("%s has no command and no tool, and the contract declares no reason: let it take a token (x-launchway-bearer: true), or say why not (x-launchway-session)", op.ID)
		}
	}
}

// A sentence can explain anything, so each route that says in words why it takes a signed-in person only is named here: a new one is
// added on purpose, where whoever reviews it sees it.
func TestTheRoutesThatSayWhyTheyTakeNoTokenAreTheOnesNamed(t *testing.T) {
	var got []string
	for _, op := range catalog(t).Document().Operations() {
		if op.SessionReason != "" {
			got = append(got, op.ID)
		}
	}
	slices.Sort(got)
	want := []string{"gitPurgeRepository", "openAuditTrailEntryPrivate", "pipelinesPurgePipeline", "togglesRemoveToggle", "updateProjectSettings"}
	if !slices.Equal(got, want) {
		t.Errorf("the routes with x-launchway-session are %v, want %v", got, want)
	}
}

// Not built yet: the routes of an operator, outside every Organization, have no command, since no operator token can be issued. The
// number only goes down: a command made for one lowers it, and a new operator route is not added to the pile without a look here.
func TestTheOperatorRoutesWithNoCommandOnlyGoDown(t *testing.T) {
	const notBuiltYet = 35
	n := 0
	for _, s := range catalog(t).Skipped {
		if s.Reason == faces.OperatorNotBuilt {
			n++
		}
	}
	if n != notBuiltYet {
		t.Errorf("%d operator routes have no command, pinned at %d: lower the pin when one gets a command, and do not raise it", n, notBuiltYet)
	}
}

// One operation of each kind that a token could not call before, by the name its command has: a module whose operations are wired
// keeps them.
func TestTheRulesMirrorsTogglesAndRoleServersHaveCommands(t *testing.T) {
	cat := catalog(t)
	for name, id := range map[string]string{
		"git list-ref-rules":         "gitListRefRules",
		"git sync-mirror":            "gitSyncMirror",
		"toggles create-toggle":      "togglesCreateToggle",
		"access list-role-servers":   "listRoleServers",
		"access create-role-server":  "createRoleServer",
		"access revoke-role-replica": "revokeRoleReplica",
	} {
		area, verb, _ := strings.Cut(name, " ")
		if c, ok := cat.Lookup(area, verb); !ok || c.Operation.ID != id {
			t.Errorf("%q is not the command of %s", name, id)
		}
	}
}

// The argument of voiding a join code is the code's id: the help says so, so that nobody types the code, which the shell would keep.
func TestTheHelpOfVoidingAJoinCodeAsksForItsIDAndNeverTheCode(t *testing.T) {
	text := command(t, "voidRoleJoinCode").Help()
	if !strings.Contains(text, "The id of a join code") || !strings.Contains(text, "Never the code itself") {
		t.Errorf("the help of the command:\n%s", text)
	}
}

// A token a person gave a delegation reaches an operation whose delegation names an area, so the reason such an operation has no command
// does not say that only a signed-in person may call it. No other reason names a delegation.
func TestAReasonSaysSoWhenADelegatedTokenReachesTheOperation(t *testing.T) {
	cat := catalog(t)
	const delegated = "or a token a person gave a delegation for it"
	seen := map[string]bool{}
	for _, s := range cat.Skipped {
		for _, op := range cat.Document().Operations() {
			if op.ID != s.OperationID || !strings.Contains(s.Reason, "signed-in person may call it") && !strings.Contains(s.Reason, "issues a credential") {
				continue
			}
			seen[op.ID] = true
			if says := strings.Contains(s.Reason, delegated); says != op.Delegable() || says && strings.Contains(s.Reason, "only a signed-in person") {
				t.Errorf("%s (delegable %v) says %q", op.ID, op.Delegable(), s.Reason)
			}
		}
	}
	for _, id := range []string{"withdrawInvitation", "pipelinesSetCredential", "pipelinesCreateSecretGrant", "vaultCreateEntry", "issueStationJoinCode"} {
		if !seen[id] {
			t.Errorf("%s has no reason this test reads", id)
		}
	}
}
