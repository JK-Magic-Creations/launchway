package contract_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func stationFragment(t *testing.T) contract.Fragment {
	return read(t, "contract/testdata/stations.yaml")
}

// stationFindings lints the core with the things fragment and the Station fragment, and returns the rule of each finding and the
// operation it is about ("" for the catalogue).
func stationFindings(t *testing.T, frag contract.Fragment) []string {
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

// The shape of a route a Station calls passes the lint as it is: a route of an Organization that accepts a Station's credential,
// names a permission held by Stations, and declares no header against forged requests, beside a person's route that does.
func TestTheShapeOfAStationRoutePassesTheLint(t *testing.T) {
	if found := stationFindings(t, stationFragment(t)); len(found) != 0 {
		t.Fatalf("the control was refused: %v", found)
	}
	doc, err := contract.Merge(core(t), things(t), stationFragment(t))
	if err != nil {
		t.Fatal(err)
	}
	op, ok := doc.Operation("workTestStation")
	if !ok || op.Credential != contract.CredentialStation || op.Permission != "test.work" {
		t.Fatalf("the Station route reads as %+v", op)
	}
	if p, ok := doc.Permission("test.work"); !ok || p.Held != contract.HeldByStations || len(p.Roles) != 0 {
		t.Fatalf("the permission of Stations reads as %+v", p)
	}
}

// Each way a route leaves the two shapes the rulings allow is refused by the rule that names it: a Station's permission is only for
// a route a Station calls, and a Station's route names only such a permission and only in an Organization.
func TestTheLintHoldsStationRoutesAndTheirPermissionToTheirShape(t *testing.T) {
	const credential = "      x-launchway-credential: station\n"
	const csrf = "        - $ref: \"#/components/parameters/CSRFWithSession\"\n"
	for _, m := range []mutation{
		{name: "a person's route that names the permission of Stations", from: "      x-launchway-permission: test.manage\n", to: "      x-launchway-permission: test.work\n", rule: "permission"},
		{name: "a route that names the permission of Stations and accepts a person's credential", from: credential, to: "", rule: "permission"},
		{name: "a Station route that names no permission", from: "      x-launchway-permission: test.work\n", to: "", rule: "permission"},
		{name: "a Station route that names a permission of the Organization's roles", from: "      x-launchway-permission: test.work\n", to: "      x-launchway-permission: test.manage\n", rule: "permission"},
		{name: "a Station route that names a permission of things", from: "      x-launchway-permission: test.work\n", to: "      x-launchway-permission: thing.read\n", rule: "permission"},
		{name: "a permission of Stations that a role holds", from: "    held: station\n", to: "    held: station\n    roles: [owner]\n", rule: "permissions"},
		{name: "a Station route outside any Organization", from: "      x-launchway-scope: organization\n      x-launchway-auth: required\n      x-launchway-credential: station\n", to: "      x-launchway-scope: global\n      x-launchway-auth: required\n      x-launchway-credential: station\n", rule: "credential"},
		{name: "a Station route open to all", from: "      x-launchway-auth: required\n      x-launchway-credential: station\n", to: "      x-launchway-auth: none\n      x-launchway-credential: station\n", rule: "credential"},
		{name: "a route of an Organization that accepts an operator", from: credential, to: "      x-launchway-credential: operator\n", rule: "credential"},
		{name: "a route of an Organization that accepts a kind nobody has", from: credential, to: "      x-launchway-credential: robot\n", rule: "credential"},
		{name: "a person's route that changes something without the header against forged requests", from: csrf, to: "", rule: "csrf"},
	} {
		frag := stationFragment(t)
		text := strings.Replace(string(frag.Data), m.from, m.to, 1)
		if text == string(frag.Data) {
			t.Errorf("%s: the mutation changed nothing", m.name)
			continue
		}
		frag.Data = []byte(text)
		found := false
		for _, f := range stationFindings(t, frag) {
			found = found || strings.HasPrefix(f, m.rule+" ")
		}
		if !found {
			t.Errorf("%s: no finding of the rule %s", m.name, m.rule)
		}
	}
}

// A Station sends no cookie, so a route it calls needs no header against forged requests, however it changes something; a
// person's route the same shape still needs it.
func TestAStationRouteNeedsNoHeaderAgainstForgedRequestsAndAPersonsStillDoes(t *testing.T) {
	for _, f := range stationFindings(t, stationFragment(t)) {
		if strings.HasPrefix(f, "csrf ") {
			t.Errorf("the Station route was held to the header: %s", f)
		}
	}
	doc, err := contract.Merge(core(t), things(t), stationFragment(t))
	if err != nil {
		t.Fatal(err)
	}
	station, _ := doc.Operation("workTestStation")
	person, _ := doc.Operation("manageTestStations")
	if station.Safe() || person.Safe() {
		t.Fatal("the two routes must be ones that change something")
	}
	if _, has := station.Param("header", contract.CSRFHeader); has {
		t.Error("the Station route declares the header")
	}
	if _, has := person.Param("header", contract.CSRFHeader); !has {
		t.Error("the person's route does not declare the header")
	}
}

// The step of the join of a Station is one of the steps no caller can make without a credential, and no other route may be one.
func TestTheJoinOfAStationIsACeremonyStep(t *testing.T) {
	found := false
	for _, step := range contract.CeremonySteps() {
		found = found || step == "station_join"
	}
	if !found {
		t.Error("station_join is not a ceremony step")
	}
}
