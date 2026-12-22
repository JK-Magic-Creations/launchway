package graph_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// Every statement on the evidence walks only its indexes and reads no more than a small multiple of the rows of its batch, however
// much the scope and the Organization hold.
func TestEveryStatementOnTheEvidenceWalksOnlyItsIndexes(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.seedEvidencePlans()
	cases := w.evidenceCases()
	for _, mode := range []testlib.PlanMode{testlib.Custom, testlib.Generic} {
		for _, c := range cases {
			t.Run(string(mode)+"/"+c.name, func(t *testing.T) {
				plan := testlib.ExplainBound(t, w.url, w.a.Organization().ID().String(), mode, "", "kernel/records/internal/recordsdb", c.query, c.args...)
				if p := planProblem(plan, c); p != "" {
					t.Error(p)
				}
			})
		}
	}
}

// seedEvidencePlans says a few large scopes and many of one package each.
func (w *world) seedEvidencePlans() {
	t := w.t
	t.Helper()
	const scopes, small, packages = 4, 2000, 3000
	var names, shared []string
	for i := range scopes {
		names = append(names, fmt.Sprint("r", i))
	}
	for i := range packages {
		shared = append(shared, scaleKey(i))
	}
	for i := range small {
		names = append(names, fmt.Sprint("s", i))
	}
	for chunk := range slices.Chunk(names, 500) {
		w.repos(chunk...)
	}
	for i, name := range names {
		says := shared
		if i >= scopes {
			says = shared[i-scopes : i-scopes+1]
		}
		of := manifests(name)
		if i >= scopes && i%2 == 0 {
			of.Source = "notes.lockfiles" // the listing of one source passes the others by
		}
		if _, err := w.say(w.a, of, 1, 1000, uses(name, "go.mod", says...)); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"kernel.graph_scopes", "kernel.graph_evidence", "kernel.graph_subjects"} {
		testlib.Analyze(t, w.url, table)
	}
}

// evidenceCases are the statements on the evidence, each over a batch, with the indexes it may walk.
func (w *world) evidenceCases() []planCase {
	const batch = 100
	org := w.a.Organization().ID()
	scope := graph.ScopeID(org, "notes", manifests("r1"))
	var rows []uuid.UUID
	for i := range batch {
		rows = append(rows, graph.EvidenceID(org, scope, pkg(scaleKey(i)), "go.mod"))
	}
	var subjects []uuid.UUID
	var ones, hows, props []string
	for i := range batch {
		subjects = append(subjects, graph.NodeID(org, "notes.package", scaleKey(i*7)))
		ones = append(ones, "1")
		hows, props = append(hows, "declared"), append(props, `{"license":"other"}`)
	}
	// array is the values as an array of the type given.
	array := func(of []string, kind string) string {
		return strings.Replace(texts(of...), "::text[]", "::"+kind+"[]", 1)
	}
	const (
		scopesKey   = "graph_scopes_pkey"
		scopesOpen  = "graph_scopes_org_id_id_idx"
		scopesShut  = "graph_scopes_org_id_updated_at_id_idx"
		nodesByID   = "graph_nodes_org_id_node_id_ended_at_key"
		scopesBy    = "graph_scopes_org_id_writer_source_id_idx"
		scopesAbout = "graph_scopes_org_id_writer_about_id_idx"
		evidenceKey = "graph_evidence_pkey"
		evidenceBy  = "graph_evidence_org_id_scope_id_rank_subject_id_file_id_key"
		subjectsKey = "graph_subjects_pkey"
		bySubject   = "graph_evidence_org_id_subject_id_scope_id_idx" // exact for one scope and subject too
		most        = 3 * batch
	)
	return []planCase{
		{"a scope locked", "lockScope", []string{uid(org), uid(scope)}, []string{scopesKey}, 1},
		{"a scope", "readScope", []string{uid(org), uid(scope)}, []string{scopesKey}, 1},
		{"the scopes of a source", "listScopesOfSource", []string{uid(org), "'notes'", "'notes.manifests'", uid(uuid.Nil), "100"}, []string{scopesBy}, 100},
		{"the scopes of an Organization counted", "countScopes", []string{uid(org), "101"}, []string{scopesOpen}, 101},
		{"empty scopes forgotten", "forgetEmptyScopes", []string{uid(org), "0", "10"}, []string{scopesShut, scopesKey, nodesByID}, 40},
		{"a range of a scope", "listEvidenceRange", []string{uid(org), uid(scope), "-1", uid(uuid.Nil), uid(uuid.Nil), "2", uid(uuid.Nil), uid(uuid.Nil), "101"}, []string{evidenceBy}, 101},
		{"evidence changed", "updateEvidence", []string{uid(org), uids(rows...), texts(hows...), array(props, "jsonb"), array(slices.Repeat([]string{"1"}, len(rows)), "int")}, []string{evidenceKey}, most},
		{"evidence taken away", "deleteEvidence", []string{uid(org), uids(rows...)}, []string{evidenceKey}, most},
		{"the counts locked", "lockSubjects", []string{uid(org), uids(subjects...)}, []string{subjectsKey}, most},
		{"the counts changed", "addSubjects", []string{uid(org), uids(subjects...), array(ones, "bigint")}, []string{subjectsKey}, most},
		{"the counts at nothing", "dropSubjects", []string{uid(org), uids(subjects...)}, []string{subjectsKey}, most},
		{"the nodes still said about", "nodesStillSaidAbout", []string{uids(subjects...), uid(org), "'notes'"}, []string{scopesAbout}, most},
		{"the nodes a scope says", "scopeSaysNodes", []string{uids(subjects...), uid(org), uid(scope)}, []string{evidenceBy, bySubject}, most},
	}
}
