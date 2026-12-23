// The call table of the wall suite for the queries of the Projects part: tools/walltable writes such a table next to a queries
// package, and the same text is kept here, in a test file, because a kernel package may not import the test helpers from code that
// ships (the answers of yes or no and the list of paths are collected by hand: the tool leaves them out). TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table. The queries whose
// arguments hold a time, a list of paths or a pointer are made by hand at the end (the tool leaves them to a Tune function).

package projects_test

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
)

// projectCalls is every query of the Projects part's generated package.
func projectCalls() call.Table[projectsdb.Queries] {
	return call.Table[projectsdb.Queries]{
		Names: []string{"AddDay", "AnyChildOf", "AnyProjectChangedSince", "AnyResourceIn", "ArchivedIn", "CarryResource", "CountAliases", "CountProjects", "DeleteAlias", "DeleteAliasesIn", "DeleteDays", "DeleteProject", "DeleteReports", "DeleteReportsOfRuns", "DeleteResource", "DeleteSweep", "DeleteVariable", "DropOldestAliases", "ExistingProjects", "FindAliases", "ForgetWork", "GetFollows", "GetProject", "GetProjectByPath", "GetResource", "GetSettings", "GetWork", "InsertAlias", "InsertDefaultProject", "InsertProject", "InsertReport", "InsertResource", "InsertVariable", "InsertVariableChange", "LeaderProject", "ListChildProjects", "ListHookMarks", "ListProjectRange", "ListProjectResources", "ListProjectsAfterID", "ListProjectsAmong", "ListProjectsFiltered", "ListProjectsSinceAfterID", "ListResources", "ListTopProjects", "ListVisibleResources", "ListWaitingSweeps", "LockAncestors", "LockFollowers", "LockProject", "LockResource", "LockSweep", "LockVariableName", "LockWork", "MoveDescendants", "MoveResource", "PlacedResources", "ReopenHookMark", "ReportsOf", "ResourcesAfter", "SaveSweep", "SetFollows", "SetProjectState", "SetResourceVisibility", "SetVariableLock", "SubtreeIDs", "SubtreeSize", "TrimVariableChanges", "TryLockWork", "Unfollow", "UpdateProjectPlace", "UpdateVariable", "UpsertHookMark", "UpsertSettings", "UpsertWork", "VariableChanges", "VariableCount", "VariablesNamed", "WorkRows"},
		Calls: append(variableCalls(), []call.Call[projectsdb.Queries]{
			{Name: "AddDay", Run: runAddDay},
			{Name: "DeleteDays", Run: runDeleteDays},
			{Name: "DeleteReports", Run: runDeleteReports},
			{Name: "DeleteReportsOfRuns", Run: runDeleteReportsOfRuns},
			{Name: "GetWork", Run: runGetWork},
			{Name: "InsertReport", Run: runInsertReport},
			{Name: "LockWork", Run: runLockWork}, {Name: "ReportsOf", Run: runReportsOf},
			{Name: "TryLockWork", Run: runTryLockWork}, {Name: "UpsertWork", Run: runUpsertWork},
			{Name: "WorkRows", Run: runWorkRows},
			{Name: "AnyChildOf", Run: runAnyChildOf},
			{Name: "AnyProjectChangedSince", Run: runAnyProjectChangedSince},
			{Name: "AnyResourceIn", Run: runAnyResourceIn},
			{Name: "ArchivedIn", Run: runArchivedIn},
			{Name: "CountAliases", Run: runCountAliases},
			{Name: "CountProjects", Run: runCountProjects},
			{Name: "DeleteAlias", Run: runDeleteAlias},
			{Name: "DeleteAliasesIn", Run: runDeleteAliasesIn},
			{Name: "DeleteProject", Run: runDeleteProject},
			{Name: "DeleteResource", Run: runDeleteResource},
			{Name: "DropOldestAliases", Run: runDropOldestAliases},
			{Name: "ExistingProjects", Run: runExistingProjects},
			{Name: "FindAliases", Run: runFindAliases}, {Name: "ForgetWork", Run: runForgetWork},
			{Name: "GetProject", Run: runGetProject}, {Name: "GetProjectByPath", Run: runGetProjectByPath},
			{Name: "GetFollows", Run: runGetFollows},
			{Name: "GetResource", Run: runGetResource},
			{Name: "LeaderProject", Run: runLeaderProject},
			{Name: "LockFollowers", Run: runLockFollowers},
			{Name: "SetFollows", Run: runSetFollows},
			{Name: "Unfollow", Run: runUnfollow},
			{Name: "PlacedResources", Run: runPlacedResources},
			{Name: "CarryResource", Run: runCarryResource},
			{Name: "ResourcesAfter", Run: runResourcesAfter},
			{Name: "GetSettings", Run: runGetSettings},
			{Name: "InsertAlias", Run: runInsertAlias},
			{Name: "InsertDefaultProject", Run: runInsertDefaultProject},
			{Name: "InsertProject", Run: runInsertProject},
			{Name: "InsertResource", Run: runInsertResource},
			{Name: "ListChildProjects", Run: runListChildProjects},
			{Name: "ListHookMarks", Run: runListHookMarks},
			{Name: "ListProjectRange", Run: runListProjectRange},
			{Name: "ListProjectResources", Run: runListProjectResources},
			{Name: "ListProjectsAfterID", Run: runListProjectsAfterID},
			{Name: "ListProjectsSinceAfterID", Run: runListProjectsSinceAfterID},
			{Name: "ListProjectsAmong", Run: runListProjectsAmong},
			{Name: "ListProjectsFiltered", Run: runListProjectsFiltered},
			{Name: "ListResources", Run: runListResources},
			{Name: "ListVisibleResources", Run: runListVisibleResources},
			{Name: "ListTopProjects", Run: runListTopProjects},
			{Name: "LockAncestors", Run: runLockAncestors},
			{Name: "LockProject", Run: runLockProject},
			{Name: "LockResource", Run: runLockResource},
			{Name: "MoveDescendants", Run: runMoveDescendants},
			{Name: "MoveResource", Run: runMoveResource},
			{Name: "ReopenHookMark", Run: runReopenHookMark},
			{Name: "LockSweep", Run: runLockSweep},
			{Name: "ListWaitingSweeps", Run: runListWaitingSweeps},
			{Name: "DeleteSweep", Run: runDeleteSweep},
			{Name: "SaveSweep", Run: runSaveSweep},
			{Name: "SetProjectState", Run: runSetProjectState},
			{Name: "SetResourceVisibility", Run: runSetResourceVisibility},
			{Name: "SubtreeIDs", Run: runSubtreeIDs},
			{Name: "SubtreeSize", Run: runSubtreeSize},
			{Name: "UpdateProjectPlace", Run: runUpdateProjectPlace},
			{Name: "UpsertHookMark", Run: runUpsertHookMark},
			{Name: "UpsertSettings", Run: runUpsertSettings},
		}...),
	}
}

func runAnyChildOf(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbAnyChildOfParams(v)
	call.Tune(tune, "AnyChildOf", &a1)
	collectprojectsdbAnyChildOfParams(&out.Given, a1)
	r0, err := qr.AnyChildOf(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = boolNumber(r0), true
	return out
}

func runAnyResourceIn(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbAnyResourceInParams(v)
	call.Tune(tune, "AnyResourceIn", &a1)
	collectprojectsdbAnyResourceInParams(&out.Given, a1)
	r0, err := qr.AnyResourceIn(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = boolNumber(r0), true
	return out
}

func runArchivedIn(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbArchivedInParams(v)
	call.Tune(tune, "ArchivedIn", &a1)
	collectprojectsdbArchivedInParams(&out.Given, a1)
	r0, err := qr.ArchivedIn(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runCountAliases(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbCountAliasesParams(v)
	call.Tune(tune, "CountAliases", &a1)
	collectprojectsdbCountAliasesParams(&out.Given, a1)
	r0, err := qr.CountAliases(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCountProjects(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbCountProjectsParams(v)
	call.Tune(tune, "CountProjects", &a1)
	collectprojectsdbCountProjectsParams(&out.Given, a1)
	r0, err := qr.CountProjects(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteAlias(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbDeleteAliasParams(v)
	call.Tune(tune, "DeleteAlias", &a1)
	collectprojectsdbDeleteAliasParams(&out.Given, a1)
	r0, err := qr.DeleteAlias(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteAliasesIn(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbDeleteAliasesInParams(v)
	call.Tune(tune, "DeleteAliasesIn", &a1)
	collectprojectsdbDeleteAliasesInParams(&out.Given, a1)
	r0, err := qr.DeleteAliasesIn(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteProject(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbDeleteProjectParams(v)
	call.Tune(tune, "DeleteProject", &a1)
	collectprojectsdbDeleteProjectParams(&out.Given, a1)
	r0, err := qr.DeleteProject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteResource(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbDeleteResourceParams(v)
	call.Tune(tune, "DeleteResource", &a1)
	collectprojectsdbDeleteResourceParams(&out.Given, a1)
	r0, err := qr.DeleteResource(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDropOldestAliases(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbDropOldestAliasesParams(v)
	call.Tune(tune, "DropOldestAliases", &a1)
	collectprojectsdbDropOldestAliasesParams(&out.Given, a1)
	r0, err := qr.DropOldestAliases(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, call.Bytes)
	return out
}

func runFindAliases(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := handFindAliases(v)
	call.Tune(tune, "FindAliases", &a1)
	collectprojectsdbFindAliasesParams(&out.Given, a1)
	r0, err := qr.FindAliases(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbFindAliasesRow)
	return out
}

func runGetProject(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbGetProjectParams(v)
	call.Tune(tune, "GetProject", &a1)
	collectprojectsdbGetProjectParams(&out.Given, a1)
	r0, err := qr.GetProject(ctx, a1)
	out.Err = err
	collectprojectsdbGetProjectRow(&out.Returned, r0)
	return out
}

func runGetProjectByPath(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbGetProjectByPathParams(v)
	call.Tune(tune, "GetProjectByPath", &a1)
	collectprojectsdbGetProjectByPathParams(&out.Given, a1)
	r0, err := qr.GetProjectByPath(ctx, a1)
	out.Err = err
	collectprojectsdbGetProjectByPathRow(&out.Returned, r0)
	return out
}

func runGetResource(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbGetResourceParams(v)
	call.Tune(tune, "GetResource", &a1)
	collectprojectsdbGetResourceParams(&out.Given, a1)
	r0, err := qr.GetResource(ctx, a1)
	out.Err = err
	collectprojectsdbGetResourceRow(&out.Returned, r0)
	return out
}

func runGetSettings(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "GetSettings", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.GetSettings(ctx, a1)
	out.Err = err
	collectprojectsdbGetSettingsRow(&out.Returned, r0)
	return out
}

func runInsertAlias(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbInsertAliasParams(v)
	call.Tune(tune, "InsertAlias", &a1)
	collectprojectsdbInsertAliasParams(&out.Given, a1)
	out.Err = qr.InsertAlias(ctx, a1)
	return out
}

func runInsertDefaultProject(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbInsertDefaultProjectParams(v)
	call.Tune(tune, "InsertDefaultProject", &a1)
	collectprojectsdbInsertDefaultProjectParams(&out.Given, a1)
	r0, err := qr.InsertDefaultProject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runInsertProject(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := handInsertProject(v)
	call.Tune(tune, "InsertProject", &a1)
	collectprojectsdbInsertProjectParams(&out.Given, a1)
	out.Err = qr.InsertProject(ctx, a1)
	return out
}

func runInsertResource(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbInsertResourceParams(v)
	call.Tune(tune, "InsertResource", &a1)
	collectprojectsdbInsertResourceParams(&out.Given, a1)
	out.Err = qr.InsertResource(ctx, a1)
	return out
}

func runListChildProjects(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbListChildProjectsParams(v)
	call.Tune(tune, "ListChildProjects", &a1)
	collectprojectsdbListChildProjectsParams(&out.Given, a1)
	r0, err := qr.ListChildProjects(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListChildProjectsRow)
	return out
}

func runListProjectRange(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbListProjectRangeParams(v)
	call.Tune(tune, "ListProjectRange", &a1)
	collectprojectsdbListProjectRangeParams(&out.Given, a1)
	r0, err := qr.ListProjectRange(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListProjectRangeRow)
	return out
}

func runListProjectResources(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbListProjectResourcesParams(v)
	call.Tune(tune, "ListProjectResources", &a1)
	collectprojectsdbListProjectResourcesParams(&out.Given, a1)
	r0, err := qr.ListProjectResources(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListProjectResourcesRow)
	return out
}

func runListProjectsAmong(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ListProjectsAmongParams{OrgID: v.OrgID(), Ids: v.IDs(), After: []byte(nil), RowLimit: int32(100)}
	call.Tune(tune, "ListProjectsAmong", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.IDs(&out.Given, a1.Ids)
	call.Bytes(&out.Given, a1.After)
	r0, err := qr.ListProjectsAmong(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListProjectsFilteredRowAmong)
	return out
}

func collectprojectsdbListProjectsFilteredRowAmong(dst *[]string, v projectsdb.ListProjectsAmongRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func runListProjectsFiltered(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbListProjectsFilteredParams(v)
	call.Tune(tune, "ListProjectsFiltered", &a1)
	collectprojectsdbListProjectsFilteredParams(&out.Given, a1)
	r0, err := qr.ListProjectsFiltered(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListProjectsFilteredRow)
	return out
}

func runListResources(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbListResourcesParams(v)
	call.Tune(tune, "ListResources", &a1)
	collectprojectsdbListResourcesParams(&out.Given, a1)
	r0, err := qr.ListResources(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListResourcesRow)
	return out
}

func runListTopProjects(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbListTopProjectsParams(v)
	call.Tune(tune, "ListTopProjects", &a1)
	collectprojectsdbListTopProjectsParams(&out.Given, a1)
	r0, err := qr.ListTopProjects(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbListTopProjectsRow)
	return out
}

func runListHookMarks(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ListHookMarksParams{OrgID: v.OrgID(), RowLimit: 100}
	call.Tune(tune, "ListHookMarks", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.ListHookMarks(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.ListHookMarksRow) {
		call.Text(dst, r.Module)
		call.ID(dst, r.AfterID)
		call.Text(dst, strconv.FormatBool(r.IsDone))
	})
	return out
}

func runListProjectsAfterID(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ListProjectsAfterIDParams{OrgID: v.OrgID(), After: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListProjectsAfterID", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListProjectsAfterID(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.ListProjectsAfterIDRow) {
		call.ID(dst, r.ID)
		call.IDPtr(dst, r.ParentID)
		call.Text(dst, r.Name)
		call.Bytes(dst, r.Path)
		call.IDs(dst, r.Ancestors)
		call.Text(dst, r.State)
	})
	return out
}

func runListProjectsSinceAfterID(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ListProjectsSinceAfterIDParams{OrgID: v.OrgID(), Since: callTime(), After: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListProjectsSinceAfterID", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListProjectsSinceAfterID(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.ListProjectsSinceAfterIDRow) {
		call.ID(dst, r.ID)
		call.IDPtr(dst, r.ParentID)
		call.Text(dst, r.Name)
		call.Bytes(dst, r.Path)
		call.IDs(dst, r.Ancestors)
		call.Text(dst, r.State)
	})
	return out
}

func runLockResource(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.LockResourceParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "LockResource", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.LockResource(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0.ID)
	call.Text(&out.Returned, r0.KindName)
	call.ID(&out.Returned, r0.ProjectID)
	call.Text(&out.Returned, r0.Visibility)
	return out
}

func runUpsertHookMark(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.UpsertHookMarkParams{OrgID: v.OrgID(), ID: v.ID(), Module: "wall", AfterID: v.ID(), Now: callTime()}
	call.Tune(tune, "UpsertHookMark", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.AfterID)
	out.Err = qr.UpsertHookMark(ctx, a1)
	return out
}

func runLockAncestors(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbLockAncestorsParams(v)
	call.Tune(tune, "LockAncestors", &a1)
	collectprojectsdbLockAncestorsParams(&out.Given, a1)
	r0, err := qr.LockAncestors(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbLockAncestorsRow)
	return out
}

func runLockProject(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbLockProjectParams(v)
	call.Tune(tune, "LockProject", &a1)
	collectprojectsdbLockProjectParams(&out.Given, a1)
	r0, err := qr.LockProject(ctx, a1)
	out.Err = err
	collectprojectsdbLockProjectRow(&out.Returned, r0)
	return out
}

func runMoveDescendants(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := handMoveDescendants(v)
	call.Tune(tune, "MoveDescendants", &a1)
	collectprojectsdbMoveDescendantsParams(&out.Given, a1)
	r0, err := qr.MoveDescendants(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runMoveResource(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbMoveResourceParams(v)
	call.Tune(tune, "MoveResource", &a1)
	collectprojectsdbMoveResourceParams(&out.Given, a1)
	r0, err := qr.MoveResource(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runSetProjectState(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := handSetProjectState(v)
	call.Tune(tune, "SetProjectState", &a1)
	collectprojectsdbSetProjectStateParams(&out.Given, a1)
	r0, err := qr.SetProjectState(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runSetResourceVisibility(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbSetResourceVisibilityParams(v)
	call.Tune(tune, "SetResourceVisibility", &a1)
	collectprojectsdbSetResourceVisibilityParams(&out.Given, a1)
	r0, err := qr.SetResourceVisibility(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runSubtreeIDs(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbSubtreeIDsParams(v)
	call.Tune(tune, "SubtreeIDs", &a1)
	collectprojectsdbSubtreeIDsParams(&out.Given, a1)
	r0, err := qr.SubtreeIDs(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbSubtreeIDsRow)
	return out
}

func runSubtreeSize(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbSubtreeSizeParams(v)
	call.Tune(tune, "SubtreeSize", &a1)
	collectprojectsdbSubtreeSizeParams(&out.Given, a1)
	r0, err := qr.SubtreeSize(ctx, a1)
	out.Err = err
	collectprojectsdbSubtreeSizeRow(&out.Returned, r0)
	return out
}

func runUpdateProjectPlace(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := handUpdateProjectPlace(v)
	call.Tune(tune, "UpdateProjectPlace", &a1)
	collectprojectsdbUpdateProjectPlaceParams(&out.Given, a1)
	r0, err := qr.UpdateProjectPlace(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runUpsertSettings(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := handUpsertSettings(v)
	call.Tune(tune, "UpsertSettings", &a1)
	collectprojectsdbUpsertSettingsParams(&out.Given, a1)
	r0, err := qr.UpsertSettings(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func makeprojectsdbAnyChildOfParams(v call.Values) projectsdb.AnyChildOfParams {
	var out projectsdb.AnyChildOfParams
	out.OrgID = v.OrgID()
	out.ParentID = call.Ptr(v.ID())
	return out
}

func collectprojectsdbAnyChildOfParams(dst *[]string, v projectsdb.AnyChildOfParams) {
	call.ID(dst, v.OrgID)
	call.IDPtr(dst, v.ParentID)
}

func makeprojectsdbAnyResourceInParams(v call.Values) projectsdb.AnyResourceInParams {
	var out projectsdb.AnyResourceInParams
	out.OrgID = v.OrgID()
	out.ProjectIds = v.IDs()
	return out
}

func collectprojectsdbAnyResourceInParams(dst *[]string, v projectsdb.AnyResourceInParams) {
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.ProjectIds)
}

func makeprojectsdbArchivedInParams(v call.Values) projectsdb.ArchivedInParams {
	var out projectsdb.ArchivedInParams
	out.OrgID = v.OrgID()
	out.Ids = v.IDs()
	return out
}

func collectprojectsdbArchivedInParams(dst *[]string, v projectsdb.ArchivedInParams) {
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.Ids)
}

func makeprojectsdbCountAliasesParams(v call.Values) projectsdb.CountAliasesParams {
	var out projectsdb.CountAliasesParams
	out.OrgID = v.OrgID()
	out.Bound = int32(100)
	return out
}

func collectprojectsdbCountAliasesParams(dst *[]string, v projectsdb.CountAliasesParams) {
	call.ID(dst, v.OrgID)
}

func makeprojectsdbCountProjectsParams(v call.Values) projectsdb.CountProjectsParams {
	var out projectsdb.CountProjectsParams
	out.OrgID = v.OrgID()
	out.Bound = int32(100)
	return out
}

func collectprojectsdbCountProjectsParams(dst *[]string, v projectsdb.CountProjectsParams) {
	call.ID(dst, v.OrgID)
}

func makeprojectsdbDeleteAliasParams(v call.Values) projectsdb.DeleteAliasParams {
	var out projectsdb.DeleteAliasParams
	out.OrgID = v.OrgID()
	out.Path = []byte(nil)
	return out
}

func collectprojectsdbDeleteAliasParams(dst *[]string, v projectsdb.DeleteAliasParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.Path)
}

func makeprojectsdbDeleteAliasesInParams(v call.Values) projectsdb.DeleteAliasesInParams {
	var out projectsdb.DeleteAliasesInParams
	out.OrgID = v.OrgID()
	out.FromPath = []byte(nil)
	out.ToPath = []byte(nil)
	return out
}

func collectprojectsdbDeleteAliasesInParams(dst *[]string, v projectsdb.DeleteAliasesInParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.FromPath)
	call.Bytes(dst, v.ToPath)
}

func makeprojectsdbDeleteProjectParams(v call.Values) projectsdb.DeleteProjectParams {
	var out projectsdb.DeleteProjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectprojectsdbDeleteProjectParams(dst *[]string, v projectsdb.DeleteProjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeprojectsdbDeleteResourceParams(v call.Values) projectsdb.DeleteResourceParams {
	var out projectsdb.DeleteResourceParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	return out
}

func collectprojectsdbDeleteResourceParams(dst *[]string, v projectsdb.DeleteResourceParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
}

func makeprojectsdbDropOldestAliasesParams(v call.Values) projectsdb.DropOldestAliasesParams {
	var out projectsdb.DropOldestAliasesParams
	out.OrgID = v.OrgID()
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbDropOldestAliasesParams(dst *[]string, v projectsdb.DropOldestAliasesParams) {
	call.ID(dst, v.OrgID)
}

func collectprojectsdbFindAliasesParams(dst *[]string, v projectsdb.FindAliasesParams) {
	call.ID(dst, v.OrgID)
}

func collectprojectsdbFindAliasesRow(dst *[]string, v projectsdb.FindAliasesRow) {
	call.Bytes(dst, v.Path)
	call.ID(dst, v.ProjectID)
}

func makeprojectsdbGetProjectParams(v call.Values) projectsdb.GetProjectParams {
	var out projectsdb.GetProjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectprojectsdbGetProjectParams(dst *[]string, v projectsdb.GetProjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectprojectsdbGetProjectRow(dst *[]string, v projectsdb.GetProjectRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func makeprojectsdbGetProjectByPathParams(v call.Values) projectsdb.GetProjectByPathParams {
	var out projectsdb.GetProjectByPathParams
	out.OrgID = v.OrgID()
	out.Path = []byte(nil)
	return out
}

func collectprojectsdbGetProjectByPathParams(dst *[]string, v projectsdb.GetProjectByPathParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.Path)
}

func collectprojectsdbGetProjectByPathRow(dst *[]string, v projectsdb.GetProjectByPathRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func makeprojectsdbGetResourceParams(v call.Values) projectsdb.GetResourceParams {
	var out projectsdb.GetResourceParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectprojectsdbGetResourceParams(dst *[]string, v projectsdb.GetResourceParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectprojectsdbGetResourceRow(dst *[]string, v projectsdb.GetResourceRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.ProjectID)
	call.Text(dst, v.Visibility)
}

func collectprojectsdbGetSettingsRow(dst *[]string, v projectsdb.GetSettingsRow) {
	call.ID(dst, v.ID)
}

func makeprojectsdbInsertAliasParams(v call.Values) projectsdb.InsertAliasParams {
	var out projectsdb.InsertAliasParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Path = []byte(nil)
	out.ProjectID = v.ID()
	return out
}

func collectprojectsdbInsertAliasParams(dst *[]string, v projectsdb.InsertAliasParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Bytes(dst, v.Path)
	call.ID(dst, v.ProjectID)
}

func makeprojectsdbInsertDefaultProjectParams(v call.Values) projectsdb.InsertDefaultProjectParams {
	var out projectsdb.InsertDefaultProjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Name = v.Text()
	out.Path = []byte(nil)
	out.Ancestors = v.IDs()
	return out
}

func collectprojectsdbInsertDefaultProjectParams(dst *[]string, v projectsdb.InsertDefaultProjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
}

func collectprojectsdbInsertProjectParams(dst *[]string, v projectsdb.InsertProjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
}

func makeprojectsdbInsertResourceParams(v call.Values) projectsdb.InsertResourceParams {
	var out projectsdb.InsertResourceParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	out.ProjectID = v.ID()
	out.Visibility = v.Text()
	return out
}

func collectprojectsdbInsertResourceParams(dst *[]string, v projectsdb.InsertResourceParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.ProjectID)
	call.Text(dst, v.Visibility)
}

func makeprojectsdbListChildProjectsParams(v call.Values) projectsdb.ListChildProjectsParams {
	var out projectsdb.ListChildProjectsParams
	out.OrgID = v.OrgID()
	out.ParentID = call.Ptr(v.ID())
	out.After = []byte(nil)
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbListChildProjectsParams(dst *[]string, v projectsdb.ListChildProjectsParams) {
	call.ID(dst, v.OrgID)
	call.IDPtr(dst, v.ParentID)
	call.Bytes(dst, v.After)
}

func collectprojectsdbListChildProjectsRow(dst *[]string, v projectsdb.ListChildProjectsRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func makeprojectsdbListProjectRangeParams(v call.Values) projectsdb.ListProjectRangeParams {
	var out projectsdb.ListProjectRangeParams
	out.OrgID = v.OrgID()
	out.FromPath = []byte(nil)
	out.ToPath = []byte(nil)
	out.After = []byte(nil)
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbListProjectRangeParams(dst *[]string, v projectsdb.ListProjectRangeParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.FromPath)
	call.Bytes(dst, v.ToPath)
	call.Bytes(dst, v.After)
}

func collectprojectsdbListProjectRangeRow(dst *[]string, v projectsdb.ListProjectRangeRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func makeprojectsdbListProjectResourcesParams(v call.Values) projectsdb.ListProjectResourcesParams {
	var out projectsdb.ListProjectResourcesParams
	out.OrgID = v.OrgID()
	out.ProjectID = v.ID()
	out.AfterKind = v.Text()
	out.AfterID = v.ID()
	out.RowLimit = int32(100)
	return out
}

func makeprojectsdbListProjectsFilteredParams(v call.Values) projectsdb.ListProjectsFilteredParams {
	var out projectsdb.ListProjectsFilteredParams
	out.OrgID = v.OrgID()
	out.After = []byte(nil)
	out.FromPath = []byte(nil)
	out.ToPath = []byte(nil)
	out.State = ""
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbListProjectResourcesParams(dst *[]string, v projectsdb.ListProjectResourcesParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ProjectID)
	call.Text(dst, v.AfterKind)
	call.ID(dst, v.AfterID)
}

func collectprojectsdbListProjectResourcesRow(dst *[]string, v projectsdb.ListProjectResourcesRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.ProjectID)
	call.Text(dst, v.Visibility)
}

func collectprojectsdbListProjectsFilteredParams(dst *[]string, v projectsdb.ListProjectsFilteredParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.After)
	call.Bytes(dst, v.FromPath)
	call.Bytes(dst, v.ToPath)
}

func collectprojectsdbListProjectsFilteredRow(dst *[]string, v projectsdb.ListProjectsFilteredRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func makeprojectsdbListResourcesParams(v call.Values) projectsdb.ListResourcesParams {
	var out projectsdb.ListResourcesParams
	out.OrgID = v.OrgID()
	out.ProjectID = v.ID()
	out.KindName = v.Text()
	out.After = v.ID()
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbListResourcesParams(dst *[]string, v projectsdb.ListResourcesParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ProjectID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.After)
}

func collectprojectsdbListResourcesRow(dst *[]string, v projectsdb.ListResourcesRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.ProjectID)
	call.Text(dst, v.Visibility)
}

func makeprojectsdbListTopProjectsParams(v call.Values) projectsdb.ListTopProjectsParams {
	var out projectsdb.ListTopProjectsParams
	out.OrgID = v.OrgID()
	out.After = []byte(nil)
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbListTopProjectsParams(dst *[]string, v projectsdb.ListTopProjectsParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.After)
}

func collectprojectsdbListTopProjectsRow(dst *[]string, v projectsdb.ListTopProjectsRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func makeprojectsdbLockAncestorsParams(v call.Values) projectsdb.LockAncestorsParams {
	var out projectsdb.LockAncestorsParams
	out.OrgID = v.OrgID()
	out.Ids = v.IDs()
	return out
}

func collectprojectsdbLockAncestorsParams(dst *[]string, v projectsdb.LockAncestorsParams) {
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.Ids)
}

func collectprojectsdbLockAncestorsRow(dst *[]string, v projectsdb.LockAncestorsRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.State)
}

func makeprojectsdbLockProjectParams(v call.Values) projectsdb.LockProjectParams {
	var out projectsdb.LockProjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectprojectsdbLockProjectParams(dst *[]string, v projectsdb.LockProjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectprojectsdbLockProjectRow(dst *[]string, v projectsdb.LockProjectRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.Text(dst, v.State)
}

func collectprojectsdbMoveDescendantsParams(dst *[]string, v projectsdb.MoveDescendantsParams) {
	call.IDs(dst, v.NewAncestors)
	call.IDs(dst, v.Ids)
	call.Each(dst, v.Paths, call.Bytes)
	call.ID(dst, v.OrgID)
}

func makeprojectsdbMoveResourceParams(v call.Values) projectsdb.MoveResourceParams {
	var out projectsdb.MoveResourceParams
	out.ProjectID = v.ID()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	out.FromProjectID = v.ID()
	return out
}

func collectprojectsdbMoveResourceParams(dst *[]string, v projectsdb.MoveResourceParams) {
	call.ID(dst, v.ProjectID)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.FromProjectID)
}

func collectprojectsdbSetProjectStateParams(dst *[]string, v projectsdb.SetProjectStateParams) {
	call.Text(dst, v.State)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeprojectsdbSetResourceVisibilityParams(v call.Values) projectsdb.SetResourceVisibilityParams {
	var out projectsdb.SetResourceVisibilityParams
	out.Visibility = v.Text()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	return out
}

func collectprojectsdbSetResourceVisibilityParams(dst *[]string, v projectsdb.SetResourceVisibilityParams) {
	call.Text(dst, v.Visibility)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
}

func makeprojectsdbSubtreeIDsParams(v call.Values) projectsdb.SubtreeIDsParams {
	var out projectsdb.SubtreeIDsParams
	out.OrgID = v.OrgID()
	out.FromPath = []byte(nil)
	out.ToPath = []byte(nil)
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbSubtreeIDsParams(dst *[]string, v projectsdb.SubtreeIDsParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.FromPath)
	call.Bytes(dst, v.ToPath)
}

func collectprojectsdbSubtreeIDsRow(dst *[]string, v projectsdb.SubtreeIDsRow) {
	call.ID(dst, v.ID)
	call.Bytes(dst, v.Path)
	call.Text(dst, v.Name)
	call.Text(dst, v.State)
}

func makeprojectsdbSubtreeSizeParams(v call.Values) projectsdb.SubtreeSizeParams {
	var out projectsdb.SubtreeSizeParams
	out.OrgID = v.OrgID()
	out.FromPath = []byte(nil)
	out.ToPath = []byte(nil)
	out.Bound = int32(100)
	return out
}

func collectprojectsdbSubtreeSizeParams(dst *[]string, v projectsdb.SubtreeSizeParams) {
	call.ID(dst, v.OrgID)
	call.Bytes(dst, v.FromPath)
	call.Bytes(dst, v.ToPath)
}

func collectprojectsdbSubtreeSizeRow(_ *[]string, _ projectsdb.SubtreeSizeRow) {
}

func collectprojectsdbUpdateProjectPlaceParams(dst *[]string, v projectsdb.UpdateProjectPlaceParams) {
	call.IDPtr(dst, v.ParentID)
	call.Text(dst, v.Name)
	call.Bytes(dst, v.Path)
	call.IDs(dst, v.Ancestors)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectprojectsdbUpsertSettingsParams(dst *[]string, v projectsdb.UpsertSettingsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

// boolNumber is an answer of yes or no as the number the suite compares: a yes about another Organization's rows would say they exist.
func boolNumber(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// callTime is the time the hand-made arguments carry.
func callTime() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }

func handFindAliases(v call.Values) projectsdb.FindAliasesParams {
	return projectsdb.FindAliasesParams{OrgID: v.OrgID(), Paths: [][]byte{[]byte(v.Text())}}
}

func handInsertProject(v call.Values) projectsdb.InsertProjectParams {
	return projectsdb.InsertProjectParams{OrgID: v.OrgID(), ID: v.ID(), Name: "wall", Path: []byte(v.Text()), Ancestors: []uuid.UUID{v.ID()}, Depth: 1, Now: callTime()}
}

func handMoveDescendants(v call.Values) projectsdb.MoveDescendantsParams {
	ids := v.IDs()
	paths := make([][]byte, len(ids))
	for i := range ids {
		paths[i] = []byte("moved/" + strconv.Itoa(i))
	}
	return projectsdb.MoveDescendantsParams{NewAncestors: v.IDs(), FirstKept: 1, Now: callTime(), Ids: ids, Paths: paths, OrgID: v.OrgID()}
}

func handSetProjectState(v call.Values) projectsdb.SetProjectStateParams {
	at := callTime()
	return projectsdb.SetProjectStateParams{State: "archived", ArchivedAt: &at, Now: at, OrgID: v.OrgID(), ID: v.ID(), Version: 1}
}

func handUpdateProjectPlace(v call.Values) projectsdb.UpdateProjectPlaceParams {
	return projectsdb.UpdateProjectPlaceParams{Name: "wall", Path: []byte(v.Text()), Ancestors: []uuid.UUID{v.ID()}, Depth: 1, Now: callTime(), OrgID: v.OrgID(), ID: v.ID(), Version: 1}
}

func handUpsertSettings(v call.Values) projectsdb.UpsertSettingsParams {
	return projectsdb.UpsertSettingsParams{OrgID: v.OrgID(), ID: v.ID(), MaxDepth: 4, Now: callTime(), Version: 1}
}

func runReopenHookMark(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ReopenHookMarkParams{OrgID: v.OrgID(), Module: "projects_graph", AfterID: v.ID(), IsDone: true, Now: callTime()}
	call.Tune(tune, "ReopenHookMark", &a1)
	call.IDs(&out.Given, []uuid.UUID{a1.AfterID})
	out.Err = qr.ReopenHookMark(ctx, a1)
	return out
}

func runAnyProjectChangedSince(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.AnyProjectChangedSinceParams{OrgID: v.OrgID(), Since: callTime()}
	call.Tune(tune, "AnyProjectChangedSince", &a1)
	r0, err := qr.AnyProjectChangedSince(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = boolNumber(r0), true
	return out
}

func runExistingProjects(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ExistingProjectsParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}}
	call.Tune(tune, "ExistingProjects", &a1)
	call.IDs(&out.Given, a1.Ids)
	r0, err := qr.ExistingProjects(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runLockSweep(ctx context.Context, qr *projectsdb.Queries, _ call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	_, out.Err = qr.LockSweep(ctx, "wall")
	return out
}

func runSaveSweep(ctx context.Context, qr *projectsdb.Queries, _ call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	out.Err = qr.SaveSweep(ctx, projectsdb.SaveSweepParams{ID: uuid.New(), Name: "wall", Build: "wall", BeganAt: callTime(), SeenAt: callTime()})
	return out
}

func runListWaitingSweeps(ctx context.Context, qr *projectsdb.Queries, _ call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	_, out.Err = qr.ListWaitingSweeps(ctx, projectsdb.ListWaitingSweepsParams{Prefix: "wall/", FromName: "wall/", RowLimit: 100})
	return out
}

func runDeleteSweep(ctx context.Context, qr *projectsdb.Queries, _ call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	out.Err = qr.DeleteSweep(ctx, "wall")
	return out
}

func runListVisibleResources(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ListVisibleResourcesParams(makeprojectsdbListResourcesParams(v))
	call.Tune(tune, "ListVisibleResources", &a1)
	collectprojectsdbListResourcesParams(&out.Given, projectsdb.ListResourcesParams(a1))
	r0, err := qr.ListVisibleResources(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.ListVisibleResourcesRow) {
		collectprojectsdbListResourcesRow(dst, projectsdb.ListResourcesRow(r))
	})
	return out
}

func runGetFollows(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.GetFollowsParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "GetFollows", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.GetFollows(ctx, a1)
	out.Err = err
	call.IDPtr(&out.Returned, r0.FollowsID)
	return out
}

func runLeaderProject(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.LeaderProjectParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "LeaderProject", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.LeaderProject(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0)
	return out
}

func runLockFollowers(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	leader := v.ID()
	a1 := projectsdb.LockFollowersParams{OrgID: v.OrgID(), FollowsID: &leader, RowLimit: 100}
	call.Tune(tune, "LockFollowers", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.IDPtr(&out.Given, a1.FollowsID)
	r0, err := qr.LockFollowers(ctx, a1)
	out.Err = err
	for _, row := range r0 {
		call.ID(&out.Returned, row.ID)
		call.ID(&out.Returned, row.ProjectID)
	}
	return out
}

func runSetFollows(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	leader := v.ID()
	a1 := projectsdb.SetFollowsParams{OrgID: v.OrgID(), ID: v.ID(), FollowsID: &leader, IsFollowing: true}
	call.Tune(tune, "SetFollows", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	call.IDPtr(&out.Given, a1.FollowsID)
	out.Err = qr.SetFollows(ctx, a1)
	return out
}

func runUnfollow(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	leader := v.ID()
	a1 := projectsdb.UnfollowParams{OrgID: v.OrgID(), FollowsID: &leader}
	call.Tune(tune, "Unfollow", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.IDPtr(&out.Given, a1.FollowsID)
	out.Err = qr.Unfollow(ctx, a1)
	return out
}

func runPlacedResources(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.PlacedResourcesParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}}
	call.Tune(tune, "PlacedResources", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.IDs(&out.Given, a1.Ids)
	r0, err := qr.PlacedResources(ctx, a1)
	out.Err = err
	for _, row := range r0 {
		call.ID(&out.Returned, row.ID)
	}
	return out
}

func runResourcesAfter(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ResourcesAfterParams{OrgID: v.OrgID(), RowLimit: 100}
	call.Tune(tune, "ResourcesAfter", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.ResourcesAfter(ctx, a1)
	out.Err = err
	for _, row := range r0 {
		call.ID(&out.Returned, row.ID)
	}
	return out
}

func runCarryResource(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.CarryResourceParams{OrgID: v.OrgID(), ID: v.ID(), KindName: "git.repository", Visibility: "private"}
	call.Tune(tune, "CarryResource", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	out.Err = qr.CarryResource(ctx, a1)
	return out
}

func runAddDay(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.AddDayParams{OrgID: v.OrgID(), ID: v.ID(), ResourceID: v.ID(), Day: 1, Runs: 1}
	call.Tune(tune, "AddDay", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ResourceID)
	out.Err = qr.AddDay(ctx, a1)
	return out
}

func runDeleteDays(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.DeleteDaysParams{OrgID: v.OrgID(), ResourceID: v.ID(), FromDay: 1, IsFrom: true}
	call.Tune(tune, "DeleteDays", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ResourceID)
	out.Err = qr.DeleteDays(ctx, a1)
	return out
}

func runDeleteReports(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.DeleteReportsParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}}
	call.Tune(tune, "DeleteReports", &a1)
	call.ID(&out.Given, a1.OrgID)
	for _, id := range a1.Ids {
		call.ID(&out.Given, id)
	}
	out.Err = qr.DeleteReports(ctx, a1)
	return out
}

func runDeleteReportsOfRuns(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.DeleteReportsOfRunsParams{OrgID: v.OrgID(), ResourceID: v.ID(), EndedIds: []uuid.UUID{v.ID()}, GoingIds: []uuid.UUID{v.ID()}}
	call.Tune(tune, "DeleteReportsOfRuns", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ResourceID)
	out.Err = qr.DeleteReportsOfRuns(ctx, a1)
	return out
}

func runInsertReport(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.InsertReportParams{OrgID: v.OrgID(), ID: v.ID(), ResourceID: v.ID(), RunID: v.ID(), RunNumber: 1, Status: "succeeded", At: callTime()}
	call.Tune(tune, "InsertReport", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ResourceID)
	out.Err = qr.InsertReport(ctx, a1)
	return out
}

func runUpsertWork(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.UpsertWorkParams{OrgID: v.OrgID(), ID: v.ID(), LastRunID: v.ID(), LastRunNumber: 1, LastRunStatus: "succeeded", LastRunAt: callTime()}
	call.Tune(tune, "UpsertWork", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	out.Err = qr.UpsertWork(ctx, a1)
	return out
}

// forOne runs a statement that names the Organization and one id: given says which they are after any tuning.
func forOne[P any](tune call.TuneFunc, name string, a1 P, given func(P) (uuid.UUID, uuid.UUID), do func(P) ([]uuid.UUID, error)) call.Outcome {
	var out call.Outcome
	call.Tune(tune, name, &a1)
	org, id := given(a1)
	call.ID(&out.Given, org)
	call.ID(&out.Given, id)
	returned, err := do(a1)
	out.Err = err
	for _, r := range returned {
		call.ID(&out.Returned, r)
	}
	return out
}

func runForgetWork(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	return forOne(tune, "ForgetWork", projectsdb.ForgetWorkParams{OrgID: v.OrgID(), ID: v.ID()},
		func(a projectsdb.ForgetWorkParams) (uuid.UUID, uuid.UUID) { return a.OrgID, a.ID },
		func(a projectsdb.ForgetWorkParams) ([]uuid.UUID, error) { return nil, qr.ForgetWork(ctx, a) })
}

func runLockWork(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	return forOne(tune, "LockWork", projectsdb.LockWorkParams{OrgID: v.OrgID(), ID: v.ID()},
		func(a projectsdb.LockWorkParams) (uuid.UUID, uuid.UUID) { return a.OrgID, a.ID },
		func(a projectsdb.LockWorkParams) ([]uuid.UUID, error) {
			id, err := qr.LockWork(ctx, a)
			return []uuid.UUID{id}, err
		})
}

func runTryLockWork(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.TryLockWorkParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "TryLockWork", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.TryLockWork(ctx, a1)
	out.Err = err
	for _, id := range r0 {
		call.ID(&out.Returned, id)
	}
	return out
}

func runGetWork(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.GetWorkParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}}
	call.Tune(tune, "GetWork", &a1)
	call.ID(&out.Given, a1.OrgID)
	for _, id := range a1.Ids {
		call.ID(&out.Given, id)
	}
	r0, err := qr.GetWork(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.GetWorkRow) {
		call.ID(dst, r.ID)
		call.ID(dst, r.LastRunID)
	})
	return out
}

func runReportsOf(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.ReportsOfParams{OrgID: v.OrgID(), ResourceID: v.ID(), RowLimit: 100}
	call.Tune(tune, "ReportsOf", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ResourceID)
	r0, err := qr.ReportsOf(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.ReportsOfRow) {
		call.ID(dst, r.ID)
		call.ID(dst, r.RunID)
	})
	return out
}

func runWorkRows(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.WorkRowsParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}, RowLimit: 100}
	call.Tune(tune, "WorkRows", &a1)
	call.ID(&out.Given, a1.OrgID)
	for _, id := range a1.Ids {
		call.ID(&out.Given, id)
	}
	r0, err := qr.WorkRows(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r projectsdb.WorkRowsRow) {
		call.ID(dst, r.ResourceID)
		call.ID(dst, r.RunID)
	})
	return out
}

func runDeleteVariable(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbDeleteVariableParams(v)
	call.Tune(tune, "DeleteVariable", &a1)
	collectprojectsdbDeleteVariableParams(&out.Given, a1)
	out.Err = qr.DeleteVariable(ctx, a1)
	return out
}

func runInsertVariable(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbInsertVariableParams(v)
	call.Tune(tune, "InsertVariable", &a1)
	collectprojectsdbInsertVariableParams(&out.Given, a1)
	r0, err := qr.InsertVariable(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runInsertVariableChange(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbInsertVariableChangeParams(v)
	call.Tune(tune, "InsertVariableChange", &a1)
	collectprojectsdbInsertVariableChangeParams(&out.Given, a1)
	out.Err = qr.InsertVariableChange(ctx, a1)
	return out
}

func runLockVariableName(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.LockVariableNameParams{OrgID: v.OrgID(), ProjectID: call.Ptr(v.ID()), Name: v.Text(), RowLimit: int32(100)}
	call.Tune(tune, "LockVariableName", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.IDPtr(&out.Given, a1.ProjectID)
	call.Text(&out.Given, a1.Name)
	r0, err := qr.LockVariableName(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, row projectsdb.LockVariableNameRow) {
		collectprojectsdbVariablesNamedRow(dst, projectsdb.VariablesNamedRow(row))
	})
	return out
}

func runSetVariableLock(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.SetVariableLockParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "SetVariableLock", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	out.Err = qr.SetVariableLock(ctx, a1)
	return out
}

func runUpdateVariable(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbUpdateVariableParams(v)
	call.Tune(tune, "UpdateVariable", &a1)
	collectprojectsdbUpdateVariableParams(&out.Given, a1)
	out.Err = qr.UpdateVariable(ctx, a1)
	return out
}

func runVariableChanges(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbVariableChangesParams(v)
	call.Tune(tune, "VariableChanges", &a1)
	collectprojectsdbVariableChangesParams(&out.Given, a1)
	r0, err := qr.VariableChanges(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbVariableChangesRow)
	return out
}

func runVariableCount(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbVariableCountParams(v)
	call.Tune(tune, "VariableCount", &a1)
	collectprojectsdbVariableCountParams(&out.Given, a1)
	r0, err := qr.VariableCount(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runVariablesNamed(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeprojectsdbVariablesNamedParams(v)
	call.Tune(tune, "VariablesNamed", &a1)
	collectprojectsdbVariablesNamedParams(&out.Given, a1)
	r0, err := qr.VariablesNamed(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectprojectsdbVariablesNamedRow)
	return out
}

func makeprojectsdbDeleteVariableParams(v call.Values) projectsdb.DeleteVariableParams {
	var out projectsdb.DeleteVariableParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectprojectsdbDeleteVariableParams(dst *[]string, v projectsdb.DeleteVariableParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeprojectsdbInsertVariableParams(v call.Values) projectsdb.InsertVariableParams {
	var out projectsdb.InsertVariableParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.ProjectID = call.Ptr(v.ID())
	out.Name = v.Text()
	out.Environment = v.Text()
	out.TypeName = v.Text()
	out.Value = v.Text()
	out.Description = v.Text()
	return out
}

func collectprojectsdbInsertVariableParams(dst *[]string, v projectsdb.InsertVariableParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ProjectID)
	call.Text(dst, v.Name)
	call.Text(dst, v.Environment)
	call.Text(dst, v.TypeName)
	call.Text(dst, v.Value)
	call.Text(dst, v.Description)
}

func makeprojectsdbInsertVariableChangeParams(v call.Values) projectsdb.InsertVariableChangeParams {
	var out projectsdb.InsertVariableChangeParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.ProjectID = call.Ptr(v.ID())
	out.Name = v.Text()
	out.Environment = v.Text()
	out.Action = v.Text()
	out.Value = v.Text()
	return out
}

func collectprojectsdbInsertVariableChangeParams(dst *[]string, v projectsdb.InsertVariableChangeParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ProjectID)
	call.Text(dst, v.Name)
	call.Text(dst, v.Environment)
	call.Text(dst, v.Action)
	call.Text(dst, v.Value)
}

func makeprojectsdbUpdateVariableParams(v call.Values) projectsdb.UpdateVariableParams {
	var out projectsdb.UpdateVariableParams
	out.TypeName = v.Text()
	out.Value = v.Text()
	out.Description = v.Text()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectprojectsdbUpdateVariableParams(dst *[]string, v projectsdb.UpdateVariableParams) {
	call.Text(dst, v.TypeName)
	call.Text(dst, v.Value)
	call.Text(dst, v.Description)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeprojectsdbVariableChangesParams(v call.Values) projectsdb.VariableChangesParams {
	var out projectsdb.VariableChangesParams
	out.OrgID = v.OrgID()
	out.Name = v.Text()
	out.ProjectID = call.Ptr(v.ID())
	out.Before = v.ID()
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbVariableChangesParams(dst *[]string, v projectsdb.VariableChangesParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Name)
	call.IDPtr(dst, v.ProjectID)
	call.ID(dst, v.Before)
}

func collectprojectsdbVariableChangesRow(dst *[]string, v projectsdb.VariableChangesRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Environment)
	call.Text(dst, v.Action)
	call.Text(dst, v.Value)
}

func makeprojectsdbVariableCountParams(v call.Values) projectsdb.VariableCountParams {
	var out projectsdb.VariableCountParams
	out.OrgID = v.OrgID()
	out.ProjectID = call.Ptr(v.ID())
	return out
}

func collectprojectsdbVariableCountParams(dst *[]string, v projectsdb.VariableCountParams) {
	call.ID(dst, v.OrgID)
	call.IDPtr(dst, v.ProjectID)
}

func makeprojectsdbVariablesNamedParams(v call.Values) projectsdb.VariablesNamedParams {
	var out projectsdb.VariablesNamedParams
	out.OrgID = v.OrgID()
	out.ProjectID = call.Ptr(v.ID())
	out.Names = v.Texts()
	out.RowLimit = int32(100)
	return out
}

func collectprojectsdbVariablesNamedParams(dst *[]string, v projectsdb.VariablesNamedParams) {
	call.ID(dst, v.OrgID)
	call.IDPtr(dst, v.ProjectID)
	call.Texts(dst, v.Names)
}

func collectprojectsdbVariablesNamedRow(dst *[]string, v projectsdb.VariablesNamedRow) {
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.ProjectID)
	call.Text(dst, v.Name)
	call.Text(dst, v.Environment)
	call.Text(dst, v.TypeName)
	call.Text(dst, v.Value)
	call.Text(dst, v.Description)
}

func runTrimVariableChanges(ctx context.Context, qr *projectsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := projectsdb.TrimVariableChangesParams{OrgID: v.OrgID(), Name: v.Text(), ProjectID: call.Ptr(v.ID())}
	call.Tune(tune, "TrimVariableChanges", &a1)
	call.ID(&out.Given, a1.OrgID)
	out.Err = qr.TrimVariableChanges(ctx, a1)
	return out
}

// variableCalls are the queries of the variables of an Organization and its Projects.
func variableCalls() []call.Call[projectsdb.Queries] {
	return []call.Call[projectsdb.Queries]{
		{Name: "DeleteVariable", Run: runDeleteVariable},
		{Name: "InsertVariable", Run: runInsertVariable},
		{Name: "InsertVariableChange", Run: runInsertVariableChange},
		{Name: "LockVariableName", Run: runLockVariableName},
		{Name: "SetVariableLock", Run: runSetVariableLock},
		{Name: "TrimVariableChanges", Run: runTrimVariableChanges},
		{Name: "UpdateVariable", Run: runUpdateVariable},
		{Name: "VariableChanges", Run: runVariableChanges},
		{Name: "VariableCount", Run: runVariableCount},
		{Name: "VariablesNamed", Run: runVariablesNamed},
	}
}
