package contract_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func roleFragment(t *testing.T) contract.Fragment {
	return read(t, "contract/testdata/roles.yaml")
}

// roleFindings lints the core with the things fragment and the role fragment, and returns the rule of each finding and the operation
// it is about ("" for the catalogue).
func roleFindings(t *testing.T, frag contract.Fragment) []string {
	t.Helper()
	doc, err := contract.Merge(core(t), things(t), frag)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range doc.Lint() {
		out = append(out, f.Rule+" "+f.Operation)
	}
	return out
}

// The shape of a route a replica calls passes the lint as it is: a route outside any Organization that accepts a replica's
// credential, names a permission held by replicas, and declares no header against forged requests, beside a person's route that does.
func TestTheShapeOfAReplicaRoutePassesTheLint(t *testing.T) {
	if found := roleFindings(t, roleFragment(t)); len(found) != 0 {
		t.Fatalf("the control was refused: %v", found)
	}
	doc, err := contract.Merge(core(t), things(t), roleFragment(t))
	if err != nil {
		t.Fatal(err)
	}
	op, ok := doc.Operation("workTestReplica")
	if !ok || op.Credential != contract.CredentialRole || op.Permission != "test.replica" || op.Scope != "global" {
		t.Fatalf("the replica route reads as %+v", op)
	}
	if p, ok := doc.Permission("test.replica"); !ok || p.Held != contract.HeldByRoles || len(p.Roles) != 0 {
		t.Fatalf("the permission of replicas reads as %+v", p)
	}
}

// Each way a route leaves the shapes the rulings allow is refused by the rule that names it: a replica's permission is only for a
// route a replica calls, and a replica's route names only such a permission and stays outside any Organization.
func TestTheLintHoldsReplicaRoutesAndTheirPermissionToTheirShape(t *testing.T) {
	const credential = "      x-launchway-credential: role\n"
	for _, m := range []mutation{
		{name: "a person's route that names the permission of replicas", from: "      x-launchway-permission: test.manage\n", to: "      x-launchway-permission: test.replica\n", rule: "permission"},
		{name: "a replica route that names no permission", from: "      x-launchway-permission: test.replica\n", to: "", rule: "permission"},
		{name: "a replica route that names a permission of the Organization's roles", from: "      x-launchway-permission: test.replica\n", to: "      x-launchway-permission: test.manage\n", rule: "permission"},
		{name: "a replica route that names a permission of things", from: "      x-launchway-permission: test.replica\n", to: "      x-launchway-permission: thing.read\n", rule: "permission"},
		{name: "a permission of replicas that a role holds", from: "    held: role\n", to: "    held: role\n    roles: [owner]\n", rule: "permissions"},
		{name: "a replica route inside an Organization", from: "      x-launchway-scope: global\n      x-launchway-auth: required\n" + credential, to: "      x-launchway-scope: organization\n      x-launchway-auth: required\n" + credential, rule: "credential"},
		{name: "a replica route open to all", from: "      x-launchway-auth: required\n" + credential, to: "      x-launchway-auth: none\n" + credential, rule: "credential"},
		{name: "a route that accepts a kind nobody has", from: credential, to: "      x-launchway-credential: robot\n", rule: "credential"},
	} {
		frag := roleFragment(t)
		text := strings.Replace(string(frag.Data), m.from, m.to, 1)
		if text == string(frag.Data) {
			t.Errorf("%s: the mutation changed nothing", m.name)
			continue
		}
		frag.Data = []byte(text)
		found := false
		for _, f := range roleFindings(t, frag) {
			found = found || strings.HasPrefix(f, m.rule+" ")
		}
		if !found {
			t.Errorf("%s: no finding of the rule %s", m.name, m.rule)
		}
	}
}
