package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// The routes of rules of refs, push mirrors, toggles and role servers that take a token each refuse one without the permission, and one of
// another Organization, through the server's own door and Authorizer. A viewer holds the permission of none of them.
func TestTheRoutesOfRulesMirrorsTogglesAndRoleServersRefuseATokenWithoutTheRight(t *testing.T) {
	w := newGitTokenWorld(t)
	ops := map[string]contract.Operation{}
	for _, op := range builtDocument(t).Operations() {
		ops[op.ID] = op
	}
	// A toggle's removal takes no token, so it is not among them.
	routes := []string{
		"gitListRefRules", "gitGetRefRule", "gitGetRefProtection", "gitListOrgRefRules", "gitGetOrgRefRule",
		"gitListMirrors", "gitGetMirror", "gitUpdateMirror", "gitDeleteMirror", "gitSyncMirror", "gitReconcileDisk",
		"togglesCreateToggle", "togglesUpdateToggle", "togglesArchiveToggle",
		"listRoleServers", "getRoleServer", "createRoleServer", "listRoleReplicas", "getRoleReplica",
		"rejectRoleReplica", "revokeRoleReplica", "rejectPendingRoleReplicas", "voidRoleJoinCode",
	}
	w.repository(t, "payments", "private")
	send := func(op contract.Operation, organization string, token access.Minted) (int, string) {
		path := strings.ReplaceAll(op.Path, "{organization}", organization)
		path = strings.ReplaceAll(path, "{repository}", "payments")
		path = strings.ReplaceAll(path, "{toggle}", "new-payments")
		for _, id := range []string{"{rule}", "{mirror}", "{project}", "{server}", "{replica}", "{code}"} {
			path = strings.ReplaceAll(path, id, uuid.NewString())
		}
		if op.ID == "gitGetRefProtection" {
			path += "?ref=refs/heads/main" // its one required query parameter
		}
		body := ""
		if op.Body != nil {
			body = "{}"
			if len(op.Body.Examples) > 0 {
				example, err := json.Marshal(op.Body.Examples[0])
				if err != nil {
					t.Fatal(err)
				}
				body = string(example)
			}
		}
		status, answer, _ := w.r.call(op.Method, path, "", body, "Authorization", "Bearer "+token.Text, "Idempotency-Key", uuid.NewString(), "If-Match", `"1"`)
		return status, answer
	}
	for _, id := range routes {
		op, ok := ops[id]
		if !ok || !op.Bearer {
			t.Fatalf("%s is not a route that takes a token", id)
		}
		status, answer := send(op, "acme", w.viewer)
		if _, refused := w.rights.refused.Load(refusalOf(id, w.viewer.ID)); status != 404 || !refused {
			t.Errorf("%s by a viewer: %d %s, refused by the Authorizer: %v", id, status, answer, refused)
		}
		status, answer = send(op, "acme", w.stranger)
		noneStatus, none := send(op, "nothing-here", w.stranger)
		if status != 404 || noneStatus != 404 {
			t.Errorf("%s by another Organization's token: %d %s; where there is none: %d %s", id, status, answer, noneStatus, none)
			continue
		}
		sameProblem(t, id+" by another Organization's token", status, []byte(answer), noneStatus, []byte(none))
		// The same question is not refused to the Owner, so the refusals above are of the rights and of nothing else in the request.
		status, answer = send(op, "acme", w.owner)
		if _, refused := w.rights.refused.Load(refusalOf(id, w.owner.ID)); refused {
			t.Errorf("%s by the Owner: %d %s", id, status, answer)
		}
	}
}
