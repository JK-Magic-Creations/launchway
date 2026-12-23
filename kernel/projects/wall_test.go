package projects_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The wall suite runs every query of the part against the rows of another Organization: none reads, changes or names them.
func TestTheWallSuitePassesTheProjectsTables(t *testing.T) {
	wall.Run(t, wall.Module[projectsdb.Queries]{
		Name:   "kernel",
		Tables: []string{"projects", "project_aliases", "project_settings", "resources", "resource_reports", "resource_work", "resource_days", "variables", "variable_changes"},
		New:    func(tx tenancy.Tx) *projectsdb.Queries { return projectsdb.New(tx) },
		Calls:  projectCalls(),
		Seed:   seedProjects,
		Tune:   tuneProjects,
	})
}

// seedProjects writes a few rows of every table for one Organization, through the part's own queries: a Project at the top and
// one below it, an alias, the settings, and a resource with a run reported and summed.
func seedProjects(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, tag string) error {
	at := callTime()
	top, child, res := uuid.New(), uuid.New(), uuid.New()
	name := "seed-" + strings.ToLower(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, tag))
	steps := []func() error{
		func() error {
			_, err := q.InsertDefaultProject(ctx, projectsdb.InsertDefaultProjectParams{OrgID: org, ID: projects.DefaultID(org), Name: projects.DefaultName,
				Path: []byte(projects.DefaultName), Ancestors: []uuid.UUID{projects.DefaultID(org)}, Now: at})
			return err
		},
		func() error {
			return q.InsertProject(ctx, projectsdb.InsertProjectParams{OrgID: org, ID: top, Name: name, Path: []byte(name), Ancestors: []uuid.UUID{top}, Depth: 1, Now: at})
		},
		func() error {
			return q.InsertProject(ctx, projectsdb.InsertProjectParams{OrgID: org, ID: child, ParentID: &top, Name: "child", Path: []byte(name + "/child"),
				Ancestors: []uuid.UUID{top, child}, Depth: 2, Now: at})
		},
		func() error {
			return q.InsertAlias(ctx, projectsdb.InsertAliasParams{OrgID: org, ID: uuid.New(), Path: []byte("old-" + name), ProjectID: top, Now: at})
		},
		func() error {
			_, err := q.UpsertSettings(ctx, projectsdb.UpsertSettingsParams{OrgID: org, ID: uuid.New(), MaxDepth: 4, Now: at})
			return err
		},
		func() error {
			return q.InsertResource(ctx, projectsdb.InsertResourceParams{OrgID: org, ID: res, KindName: "ping.thing", ProjectID: child, Visibility: projects.VisibilityPrivate, Now: at})
		},
		func() error {
			return q.InsertReport(ctx, projectsdb.InsertReportParams{OrgID: org, ID: uuid.New(), ResourceID: res, RunID: uuid.New(), RunNumber: 1, Status: "succeeded", At: at})
		},
		func() error {
			return q.UpsertWork(ctx, projectsdb.UpsertWorkParams{OrgID: org, ID: res, LastRunID: uuid.New(), LastRunNumber: 1, LastRunStatus: "succeeded", LastRunAt: at})
		},
		func() error {
			return q.AddDay(ctx, projectsdb.AddDayParams{OrgID: org, ID: uuid.New(), ResourceID: res, Day: 1, Runs: 1})
		},
		func() error {
			_, err := q.InsertVariable(ctx, projectsdb.InsertVariableParams{OrgID: org, ID: uuid.New(), Name: name, TypeName: "string", Value: "v", UpdatedAt: at})
			return err
		},
		func() error {
			_, err := q.InsertVariable(ctx, projectsdb.InsertVariableParams{OrgID: org, ID: uuid.New(), ProjectID: &child, Name: name, TypeName: "string", Value: "v", UpdatedAt: at})
			return err
		},
		func() error {
			return q.InsertVariableChange(ctx, projectsdb.InsertVariableChangeParams{OrgID: org, ID: uuid.New(), Name: name, Action: "set", Value: "v", ChangedAt: at})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// tuneProjects gives the queries values their constraints accept.
func tuneProjects(_ string, params any) {
	switch p := params.(type) {
	case *projectsdb.InsertResourceParams:
		p.KindName, p.Visibility, p.ProjectID = "ping.thing", projects.VisibilityPrivate, projects.DefaultID(p.OrgID)
	case *projectsdb.InsertAliasParams:
		p.Path, p.ProjectID = []byte("alias-"+p.ID.String()), projects.DefaultID(p.OrgID)
	case *projectsdb.SetResourceVisibilityParams:
		p.Visibility = projects.VisibilityOrganization
	case *projectsdb.InsertDefaultProjectParams:
		p.Name, p.Path = projects.DefaultName, []byte(projects.DefaultName)
	case *projectsdb.InsertProjectParams:
		p.Name = "wall"
	case *projectsdb.InsertVariableParams:
		p.Name, p.TypeName, p.ProjectID, p.Environment = "wall_"+strings.ReplaceAll(p.ID.String(), "-", ""), "string", nil, ""
	case *projectsdb.UpdateVariableParams:
		p.TypeName = "string"
	case *projectsdb.InsertVariableChangeParams:
		p.Action, p.ProjectID = "set", nil
	case *projectsdb.TrimVariableChangesParams:
		p.ProjectID, p.Keep = nil, 0
	}
}

// The call table is written by a tool in the places that have a package to put it in; here it is kept by hand, so a query added to
// the package and left out of the table would go unproved. This test reads the package and says so.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	files, err := os.ReadDir("internal/projectsdb")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var methods []string
	for _, e := range files {
		if !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		f, perr := parser.ParseFile(fset, "internal/projectsdb/"+e.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		methods = append(methods, queryMethods(f)...)
	}
	slices.Sort(methods)
	var named []string
	for _, c := range projectCalls().Calls {
		named = append(named, c.Name)
	}
	slices.Sort(named)
	if len(methods) == 0 || !slices.Equal(methods, named) || !slices.Equal(projectCalls().Names, named) {
		t.Fatalf("the package has the queries %v, the table names %v", methods, named)
	}
}

// queryMethods are the methods of Queries in a file, except the ones sqlc adds to every package.
func queryMethods(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}
		star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		if id, ok := star.X.(*ast.Ident); ok && id.Name == "Queries" && fn.Name.Name != "WithTx" {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}
