package stations_test

// The call table of the wall suite for the Stations of the identity part, kept by hand in a test file as tools/walltable writes it for a module's
// queries: the queries are in a package internal to this part, so a generated table package would sit beside them in code that
// ships. TestTheCallTableNamesEveryQuery fails when a query is added and not to the table.

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
)

// stationCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb.
func stationCalls() call.Table[stationdb.Queries] {
	return call.Table[stationdb.Queries]{
		Names: []string{"GetPool", "GetPoolByName", "GetStation", "HoldStation", "InsertJoinCode", "InsertPool", "InsertStation", "ListPools", "ListPoolsMadeBy", "ListStations", "ListStationsMadeBy", "LockStation", "PoolPresence", "PurgeClaimAssertions", "ReadJoinCode", "RevokeStation", "RotateStationKey", "SetPoolInstalls", "SetPoolServes", "StationsWithoutMaker", "TakeClaimAssertion", "UseJoinCode", "VoidJoinCode", "VoidJoinCodesByDelegations", "VoidJoinCodesMadeBy"},
		Calls: append(append(poolMakerCalls(), poolSettingCalls()...), []call.Call[stationdb.Queries]{
			{Name: "GetPool", Run: runGetPool},
			{Name: "GetPoolByName", Run: runGetPoolByName},
			{Name: "GetStation", Run: runGetStation},
			{Name: "PoolPresence", Run: runPoolPresence},
			{Name: "HoldStation", Run: runHoldStation},
			{Name: "InsertJoinCode", Run: runInsertJoinCode},
			{Name: "InsertPool", Run: runInsertPool},
			{Name: "InsertStation", Run: runInsertStation},
			{Name: "ListPools", Run: runListPools},
			{Name: "ListStations", Run: runListStations},
			{Name: "LockStation", Run: runLockStation},
			{Name: "PurgeClaimAssertions", Run: runPurgeClaimAssertions},
			{Name: "ReadJoinCode", Run: runReadJoinCode},
			{Name: "RevokeStation", Run: runRevokeStation},
			{Name: "RotateStationKey", Run: runRotateStationKey},
			{Name: "TakeClaimAssertion", Run: runTakeClaimAssertion},
			{Name: "UseJoinCode", Run: runUseJoinCode},
			{Name: "VoidJoinCode", Run: runVoidJoinCode},
		}...),
	}
}

func runGetPool(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbGetPoolParams(v)
	call.Tune(tune, "GetPool", &a1)
	collectstationdbGetPoolParams(&out.Given, a1)
	r0, err := qr.GetPool(ctx, a1)
	out.Err = err
	collectstationdbGetPoolRow(&out.Returned, r0)
	return out
}

func runGetPoolByName(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := stationdb.GetPoolByNameParams{OrgID: v.OrgID(), Name: "probe"}
	call.Tune(tune, "GetPoolByName", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.GetPoolByName(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0.ID)
	call.Text(&out.Returned, r0.Name)
	return out
}

func runPoolPresence(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := stationdb.PoolPresenceParams{OrgID: v.OrgID(), PoolID: v.ID(), RowLimit: 100}
	call.Tune(tune, "PoolPresence", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.PoolID)
	r0, err := qr.PoolPresence(ctx, a1)
	out.Err = err
	for _, labels := range r0 {
		call.Texts(&out.Returned, labels)
	}
	return out
}

func runSetPoolInstalls(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := stationdb.SetPoolInstallsParams{OrgID: v.OrgID(), ID: v.ID(), Allowed: false}
	call.Tune(tune, "SetPoolInstalls", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.SetPoolInstalls(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runSetPoolServes(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := stationdb.SetPoolServesParams{OrgID: v.OrgID(), ID: v.ID(), Serves: []uuid.UUID{}, ServesSources: []string{}, ServesEvents: []string{}}
	call.Tune(tune, "SetPoolServes", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.SetPoolServes(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runGetStation(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbGetStationParams(v)
	call.Tune(tune, "GetStation", &a1)
	collectstationdbGetStationParams(&out.Given, a1)
	r0, err := qr.GetStation(ctx, a1)
	out.Err = err
	collectstationdbGetStationRow(&out.Returned, r0)
	return out
}

func runInsertJoinCode(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	// The sealed verifier is the one field the suite cannot make; the test's Tune gives it, and every other field is made here.
	a1 := stationdb.InsertJoinCodeParams{OrgID: v.OrgID(), ID: v.ID(), PoolID: v.ID(), Labels: v.Texts()}
	call.Tune(tune, "InsertJoinCode", &a1)
	collectstationdbInsertJoinCodeParams(&out.Given, a1)
	out.Err = qr.InsertJoinCode(ctx, a1)
	return out
}

func runInsertPool(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbInsertPoolParams(v)
	call.Tune(tune, "InsertPool", &a1)
	collectstationdbInsertPoolParams(&out.Given, a1)
	out.Err = qr.InsertPool(ctx, a1)
	return out
}

func runInsertStation(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbInsertStationParams(v)
	call.Tune(tune, "InsertStation", &a1)
	collectstationdbInsertStationParams(&out.Given, a1)
	out.Err = qr.InsertStation(ctx, a1)
	return out
}

func runListPools(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbListPoolsParams(v)
	call.Tune(tune, "ListPools", &a1)
	collectstationdbListPoolsParams(&out.Given, a1)
	r0, err := qr.ListPools(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectstationdbListPoolsRow)
	return out
}

func runListStations(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbListStationsParams(v)
	call.Tune(tune, "ListStations", &a1)
	collectstationdbListStationsParams(&out.Given, a1)
	r0, err := qr.ListStations(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectstationdbListStationsRow)
	return out
}

func runReadJoinCode(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbReadJoinCodeParams(v)
	call.Tune(tune, "ReadJoinCode", &a1)
	collectstationdbReadJoinCodeParams(&out.Given, a1)
	r0, err := qr.ReadJoinCode(ctx, a1)
	out.Err = err
	collectstationdbReadJoinCodeRow(&out.Returned, r0)
	return out
}

func runRevokeStation(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbRevokeStationParams(v)
	call.Tune(tune, "RevokeStation", &a1)
	collectstationdbRevokeStationParams(&out.Given, a1)
	r0, err := qr.RevokeStation(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runRotateStationKey(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbRotateStationKeyParams(v)
	call.Tune(tune, "RotateStationKey", &a1)
	collectstationdbRotateStationKeyParams(&out.Given, a1)
	r0, err := qr.RotateStationKey(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = int64(r0), true
	return out
}

func runUseJoinCode(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbUseJoinCodeParams(v)
	call.Tune(tune, "UseJoinCode", &a1)
	collectstationdbUseJoinCodeParams(&out.Given, a1)
	r0, err := qr.UseJoinCode(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runVoidJoinCode(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbVoidJoinCodeParams(v)
	call.Tune(tune, "VoidJoinCode", &a1)
	collectstationdbVoidJoinCodeParams(&out.Given, a1)
	r0, err := qr.VoidJoinCode(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func makestationdbGetPoolParams(v call.Values) stationdb.GetPoolParams {
	var out stationdb.GetPoolParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectstationdbGetPoolParams(dst *[]string, v stationdb.GetPoolParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectstationdbGetPoolRow(dst *[]string, v stationdb.GetPoolRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Name)
}

func makestationdbGetStationParams(v call.Values) stationdb.GetStationParams {
	var out stationdb.GetStationParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectstationdbGetStationParams(dst *[]string, v stationdb.GetStationParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectstationdbGetStationRow(dst *[]string, v stationdb.GetStationRow) {
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.Bytes(dst, v.PublicKey)
	call.Texts(dst, v.Labels)
}

func collectstationdbInsertJoinCodeParams(dst *[]string, v stationdb.InsertJoinCodeParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.Texts(dst, v.Labels)
}

func makestationdbInsertPoolParams(v call.Values) stationdb.InsertPoolParams {
	var out stationdb.InsertPoolParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Name = v.Text()
	return out
}

func collectstationdbInsertPoolParams(dst *[]string, v stationdb.InsertPoolParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Name)
}

func makestationdbInsertStationParams(v call.Values) stationdb.InsertStationParams {
	var out stationdb.InsertStationParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.PoolID = v.ID()
	out.JoinCodeID = v.ID()
	out.PublicKey = []byte(nil)
	out.Labels = v.Texts()
	return out
}

func collectstationdbInsertStationParams(dst *[]string, v stationdb.InsertStationParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.ID(dst, v.JoinCodeID)
	call.Bytes(dst, v.PublicKey)
	call.Texts(dst, v.Labels)
}

func makestationdbListPoolsParams(v call.Values) stationdb.ListPoolsParams {
	var out stationdb.ListPoolsParams
	out.OrgID = v.OrgID()
	out.After = v.ID()
	out.RowLimit = int32(100)
	return out
}

func collectstationdbListPoolsParams(dst *[]string, v stationdb.ListPoolsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.After)
}

func collectstationdbListPoolsRow(dst *[]string, v stationdb.ListPoolsRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Name)
}

func makestationdbListStationsParams(v call.Values) stationdb.ListStationsParams {
	var out stationdb.ListStationsParams
	out.OrgID = v.OrgID()
	out.PoolID = v.ID()
	out.After = v.ID()
	out.RowLimit = int32(100)
	return out
}

func collectstationdbListStationsParams(dst *[]string, v stationdb.ListStationsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.PoolID)
	call.ID(dst, v.After)
}

func collectstationdbListStationsRow(dst *[]string, v stationdb.ListStationsRow) {
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.Texts(dst, v.Labels)
}

func makestationdbReadJoinCodeParams(v call.Values) stationdb.ReadJoinCodeParams {
	var out stationdb.ReadJoinCodeParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectstationdbReadJoinCodeParams(dst *[]string, v stationdb.ReadJoinCodeParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectstationdbReadJoinCodeRow(dst *[]string, v stationdb.ReadJoinCodeRow) {
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.Texts(dst, v.Labels)
}

func makestationdbRevokeStationParams(v call.Values) stationdb.RevokeStationParams {
	var out stationdb.RevokeStationParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectstationdbRevokeStationParams(dst *[]string, v stationdb.RevokeStationParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makestationdbRotateStationKeyParams(v call.Values) stationdb.RotateStationKeyParams {
	var out stationdb.RotateStationKeyParams
	out.PublicKey = []byte(nil)
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KeyVersion = int32(100)
	return out
}

func collectstationdbRotateStationKeyParams(dst *[]string, v stationdb.RotateStationKeyParams) {
	call.Bytes(dst, v.PublicKey)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makestationdbUseJoinCodeParams(v call.Values) stationdb.UseJoinCodeParams {
	var out stationdb.UseJoinCodeParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectstationdbUseJoinCodeParams(dst *[]string, v stationdb.UseJoinCodeParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makestationdbVoidJoinCodeParams(v call.Values) stationdb.VoidJoinCodeParams {
	var out stationdb.VoidJoinCodeParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectstationdbVoidJoinCodeParams(dst *[]string, v stationdb.VoidJoinCodeParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func runPurgeClaimAssertions(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbPurgeClaimAssertionsParams(v)
	call.Tune(tune, "PurgeClaimAssertions", &a1)
	collectstationdbPurgeClaimAssertionsParams(&out.Given, a1)
	r0, err := qr.PurgeClaimAssertions(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}
func makestationdbPurgeClaimAssertionsParams(v call.Values) stationdb.PurgeClaimAssertionsParams {
	var out stationdb.PurgeClaimAssertionsParams
	out.OrgID = v.OrgID()
	out.Batch = int32(100)
	return out
}
func collectstationdbPurgeClaimAssertionsParams(dst *[]string, v stationdb.PurgeClaimAssertionsParams) {
	call.ID(dst, v.OrgID)
}
func runTakeClaimAssertion(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbTakeClaimAssertionParams(v)
	call.Tune(tune, "TakeClaimAssertion", &a1)
	collectstationdbTakeClaimAssertionParams(&out.Given, a1)
	r0, err := qr.TakeClaimAssertion(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}
func makestationdbTakeClaimAssertionParams(v call.Values) stationdb.TakeClaimAssertionParams {
	var out stationdb.TakeClaimAssertionParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}
func collectstationdbTakeClaimAssertionParams(dst *[]string, v stationdb.TakeClaimAssertionParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}
func runHoldStation(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbHoldStationParams(v)
	call.Tune(tune, "HoldStation", &a1)
	collectstationdbHoldStationParams(&out.Given, a1)
	_, err := qr.HoldStation(ctx, a1)
	out.Err = err
	return out
}
func makestationdbHoldStationParams(v call.Values) stationdb.HoldStationParams {
	var out stationdb.HoldStationParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}
func collectstationdbHoldStationParams(dst *[]string, v stationdb.HoldStationParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}
func runLockStation(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makestationdbLockStationParams(v)
	call.Tune(tune, "LockStation", &a1)
	collectstationdbLockStationParams(&out.Given, a1)
	r0, err := qr.LockStation(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = int64(r0), true
	return out
}
func makestationdbLockStationParams(v call.Values) stationdb.LockStationParams {
	var out stationdb.LockStationParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}
func collectstationdbLockStationParams(dst *[]string, v stationdb.LockStationParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

// poolSettingCalls are the queries of what a pool is set to.
func poolSettingCalls() []call.Call[stationdb.Queries] {
	return []call.Call[stationdb.Queries]{{Name: "SetPoolInstalls", Run: runSetPoolInstalls}, {Name: "SetPoolServes", Run: runSetPoolServes}}
}

// poolMakerCalls are the queries of who made a pool or a join code.
func poolMakerCalls() []call.Call[stationdb.Queries] {
	return []call.Call[stationdb.Queries]{
		{Name: "StationsWithoutMaker", Run: runStationsWithoutMaker}, {Name: "ListPoolsMadeBy", Run: runListPoolsMadeBy}, {Name: "ListStationsMadeBy", Run: runListStationsMadeBy},
		{Name: "VoidJoinCodesByDelegations", Run: runVoidJoinCodesByDelegations},
		{Name: "VoidJoinCodesMadeBy", Run: runVoidJoinCodesMadeBy},
	}
}

func runStationsWithoutMaker(ctx context.Context, qr *stationdb.Queries, v call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	org := v.OrgID()
	call.ID(&out.Given, org)
	_, out.Err = qr.StationsWithoutMaker(ctx, stationdb.StationsWithoutMakerParams{OrgID: org})
	return out
}

func runListPoolsMadeBy(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := stationdb.ListPoolsMadeByParams{OrgID: v.OrgID(), CreatedBy: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListPoolsMadeBy", &a1)
	rows, err := qr.ListPoolsMadeBy(ctx, a1)
	return listed(rows, err, a1.OrgID, a1.CreatedBy)
}

func runListStationsMadeBy(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := stationdb.ListStationsMadeByParams{OrgID: v.OrgID(), CreatedBy: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListStationsMadeBy", &a1)
	rows, err := qr.ListStationsMadeBy(ctx, a1)
	return listed(rows, err, a1.OrgID, a1.CreatedBy)
}

func runVoidJoinCodesMadeBy(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := stationdb.VoidJoinCodesMadeByParams{OrgID: v.OrgID(), CreatedBy: v.ID()}
	call.Tune(tune, "VoidJoinCodesMadeBy", &a1)
	rows, err := qr.VoidJoinCodesMadeBy(ctx, a1)
	out := listed([]madeRow{}, err, a1.OrgID, a1.CreatedBy)
	call.Each(&out.Returned, rows, call.ID)
	return out
}

func runVoidJoinCodesByDelegations(ctx context.Context, qr *stationdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := stationdb.VoidJoinCodesByDelegationsParams{OrgID: v.OrgID(), DelegationIds: []uuid.UUID{v.ID()}}
	call.Tune(tune, "VoidJoinCodesByDelegations", &a1)
	out := call.Outcome{}
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.DelegationIds[0])
	rows, err := qr.VoidJoinCodesByDelegations(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, rows, call.ID)
	return out
}

// madeRow is what each query of who made a thing answers about it.
type madeRow = struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

// listed is the outcome of a query of what a member made, for the ids it was given.
func listed[R ~madeRow](rows []R, err error, given ...uuid.UUID) call.Outcome {
	out := call.Outcome{Err: err}
	for _, id := range given {
		call.ID(&out.Given, id)
	}
	call.Each(&out.Returned, rows, func(dst *[]string, r R) {
		made := madeRow(r)
		call.ID(dst, made.ID)
		call.Text(dst, made.Name)
	})
	return out
}
