package access_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// delegationWorld is a token API with an agent's account, its token and a pool to issue join codes for.
type delegationWorld struct {
	*tokenAPI
	pool, agentAccount uuid.UUID
	agent              string
	agentID            uuid.UUID
}

func newDelegationWorld(t *testing.T) *delegationWorld {
	t.Helper()
	f := newTokenAPI(t)
	pool, _ := f.s.poolAndCode(t, f.scope, "build", nil, 1)
	account := f.account(t, "lead", "agent", "maintainer")
	got := made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+account.String()+"/tokens", map[string]any{"name": "lead"}), 201)
	return &delegationWorld{tokenAPI: f, pool: pool.ID, agentAccount: account, agent: field(t, got, "token"), agentID: uuid.MustParse(field(t, got, "id"))}
}

// join asks for a join code with a token: a decision.
// join asks for a join code with a token: a decision.
func (w *delegationWorld) join(token string) int {
	return w.s.do(newBrowser("192.0.2.200"), "POST", orgPath+"/station-pools/"+w.pool.String()+"/join-codes", map[string]any{"uses": 1, "life_seconds": 600}, bearerOf(token)...).status
}

func (w *delegationWorld) delegate(t *testing.T, body map[string]any) reply {
	t.Helper()
	if _, named := body["secrets"]; !named {
		body["secrets"] = []map[string]any{{"store": "local", "key": "app/deploy"}}
	}
	return w.s.do(w.owner, "POST", orgPath+"/delegations", body)
}

func TestADelegationLetsATokenDecideWithinItAndNoLonger(t *testing.T) {
	w := newDelegationWorld(t)
	if got := w.join(w.agent); got != 403 {
		t.Fatalf("an agent decided with no delegation: %d", got)
	}
	// Not of these areas, and not from here.
	made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"secrets"}, "anywhere": true}), 201)
	if got := w.join(w.agent); got == 201 {
		t.Fatalf("a delegation of secrets issued a join code: %d", got)
	}
	made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "networks": []string{"198.51.100.0/24"}}), 201)
	if got := w.join(w.agent); got == 201 {
		t.Fatalf("a delegation was used from outside its networks: %d", got)
	}
	d := made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}), 201)
	if got := w.join(w.agent); got != 201 {
		t.Fatalf("the delegated token was refused: %d", got)
	}
	list := made(t, w.s.do(w.owner, "GET", orgPath+"/delegations", nil), 200)
	items, ok := list["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("no delegation is listed: %v", list)
	}
	if last, ok := items[len(items)-1].(map[string]any); !ok || last["id"] != d["id"] || fmt.Sprint(last["uses"]) != "1" {
		t.Errorf("the use is not counted: %v", last)
	}
	made(t, w.s.do(w.owner, "POST", orgPath+"/delegations/end-all", map[string]any{}), 200)
	if got := w.join(w.agent); got == 201 {
		t.Fatalf("an ended delegation was used: %d", got)
	}
}

// The early check is only a perhaps: what has ended between it and the transaction is refused there.
func TestWhatEndsADelegationRefusesTheNextDecision(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, w *delegationWorld, delegation string){
		"ended": func(t *testing.T, w *delegationWorld, delegation string) {
			made(t, w.s.do(w.owner, "POST", orgPath+"/delegations/"+delegation+"/end", map[string]any{}), 200)
		},
		"token revoked": func(t *testing.T, w *delegationWorld, _ string) {
			path := orgPath + "/service-accounts/" + w.agentAccount.String() + "/tokens/" + w.agentID.String() + "/revoke"
			made(t, w.s.do(w.owner, "POST", path, map[string]any{}), 204)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDelegationWorld(t)
			d := made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true}), 201)
			if got := w.join(w.agent); got != 201 {
				t.Fatalf("the delegated token was refused: %d", got)
			}
			end(t, w, field(t, d, "id"))
			if got := w.join(w.agent); got == 201 {
				t.Fatal("decided after the end")
			}
		})
	}
}

// A delegation is bound to one token: another token of the same account has nothing of it.
func TestAnotherTokenOfTheSameAccountHasNoDelegation(t *testing.T) {
	w := newDelegationWorld(t)
	other := made(t, w.s.do(w.owner, "POST", orgPath+"/service-accounts/"+w.agentAccount.String()+"/tokens", map[string]any{"name": "other"}), 201)
	made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true}), 201)
	if got := w.join(field(t, other, "token")); got == 201 {
		t.Fatal("a second token used the delegation")
	}
}

// What cannot be undone is covered only when the maker said so.
func TestADestructiveOperationNeedsItsOwnWord(t *testing.T) {
	w := newDelegationWorld(t)
	// An account whose own role holds nothing of this, so what it may do is the delegation's doing.
	viewer := w.account(t, "watcher", "agent", "viewer")
	got := made(t, w.s.do(w.owner, "POST", orgPath+"/service-accounts/"+viewer.String()+"/tokens", map[string]any{"name": "watcher"}), 201)
	w.agent, w.agentID, w.agentAccount = field(t, got, "token"), uuid.MustParse(field(t, got, "id")), viewer
	revoke := func(body map[string]any) string {
		made(t, w.delegate(t, body), 201)
		path := orgPath + "/service-accounts/" + w.agentAccount.String() + "/tokens/" + uuid.NewString() + "/revoke"
		return string(w.s.do(newBrowser("192.0.2.200"), "POST", path, map[string]any{}, bearerOf(w.agent)...).body)
	}
	// A caller who may not is told there is nothing there; one who may, that there is no such token.
	const reached = "There is no such object."
	if got := revoke(map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true}); strings.Contains(got, reached) {
		t.Errorf("without the word: %s", got)
	}
	if got := revoke(map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true, "irreversible": true}); !strings.Contains(got, reached) {
		t.Errorf("with the word: %s", got)
	}
}

func TestADelegationIsMadeByAPersonOnly(t *testing.T) {
	w := newDelegationWorld(t)
	own, id := w.token(t, w.owner, "owner")
	body := map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true}
	if got := w.s.do(newBrowser("192.0.2.200"), "POST", orgPath+"/delegations", body, bearerOf(own)...); got.status == 201 {
		t.Fatal("a token made a delegation")
	}
	for name, bad := range map[string]map[string]any{
		"neither network nor anywhere": {"token_id": id, "everything": true},
		"everything and areas":         {"token_id": id, "everything": true, "areas": []string{"secrets"}, "anywhere": true},
		"no such token":                {"token_id": uuid.New(), "everything": true, "anywhere": true},
		"too long":                     {"token_id": id, "everything": true, "anywhere": true, "expires_in_days": 91},
	} {
		if got := w.delegate(t, bad); got.status == 201 {
			t.Errorf("%s: made", name)
		}
	}
}

// The door's early answer may be stale by the time the change is made: what ended in between is refused by the transaction of the
// change, which reads the delegation, the token and the maker again.
func TestWhatEndsBetweenTheDoorAndTheChangeIsRefusedByTheChange(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, w *delegationWorld, delegation string){
		"ended": func(t *testing.T, w *delegationWorld, delegation string) {
			made(t, w.s.do(w.owner, "POST", orgPath+"/delegations/"+delegation+"/end", map[string]any{}), 200)
		},
		"token revoked": func(t *testing.T, w *delegationWorld, _ string) {
			path := orgPath + "/service-accounts/" + w.agentAccount.String() + "/tokens/" + w.agentID.String() + "/revoke"
			made(t, w.s.do(w.owner, "POST", path, map[string]any{}), 204)
		},
		"maker removed": func(t *testing.T, w *delegationWorld, _ string) {
			second, _, _, _ := w.s.invited(w.owner, "Bo", "owner")
			_, me := w.s.memberMe(w.owner)
			made(t, w.s.remove(second, me.Member), 204)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDelegationWorld(t)
			d := made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true}), 201)
			org := w.scope.Organization()
			req := api.AuthzRequest{
				Principal:   api.Principal{ID: w.agentAccount, Kind: entry.ActorAgent, Via: entry.ViaToken, TokenRef: w.agentID, Organization: org.ID().String()},
				OperationID: "issueStationJoinCode", Method: "POST", Permission: "stations.manage", Safety: "decision", Organization: org, Area: "stations",
			}
			early, err := w.s.svc.Delegation(t.Context(), req)
			if err != nil || early == nil {
				t.Fatalf("no delegation at the door: %v", err)
			}
			end(t, w, field(t, d, "id"))
			early.Relied, req.Delegation = true, early
			err = wall.InOrg(asMemberOf(t), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				return w.s.svc.HoldCaller(ctx, tx, req)
			})
			if !errors.Is(err, api.ErrDenied) || early.Bound {
				t.Fatalf("held after the end: %v", err)
			}
		})
	}
}

// A retry is answered from what was kept only for a caller who could make the change again.
func TestAStoredAnswerIsNotGivenAfterTheEnd(t *testing.T) {
	w := newDelegationWorld(t)
	made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "everything": true, "anywhere": true}), 201)
	issue := func() int {
		headers := append(bearerOf(w.agent), "Idempotency-Key", "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aaa")
		return w.s.do(newBrowser("192.0.2.200"), "POST", orgPath+"/station-pools/"+w.pool.String()+"/join-codes", map[string]any{"uses": 1, "life_seconds": 600}, headers...).status
	}
	if got := issue(); got != 201 {
		t.Fatalf("the delegated token was refused: %d", got)
	}
	made(t, w.s.do(w.owner, "POST", orgPath+"/delegations/end-all", map[string]any{}), 200)
	if got := issue(); got == 201 {
		t.Fatal("the kept answer was given after the end")
	}
}

// A route that takes no token answers one with no delegation, or one whose delegation does not cover it, as it always did.
func TestATokenOutsideADelegationIsToldAPersonIsNeeded(t *testing.T) {
	w := newDelegationWorld(t)
	withdraw := func() reply {
		return w.s.do(newBrowser("192.0.2.200"), "DELETE", orgPath+"/invitations/"+uuid.NewString(), nil, bearerOf(w.agent)...)
	}
	for _, state := range []string{"no delegation", "a delegation of another area"} {
		if got := withdraw(); got.status != 403 || !strings.Contains(string(got.body), "sign_in_required") {
			t.Errorf("%s: %d %s", state, got.status, got.body)
		}
		if state == "no delegation" {
			made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}), 201)
		}
	}
}
