package engine

import "fmt"

// The one list of migrations: which migration has which number. Migrations 1 to 23 are the block in db.go (firstMigrations); every
// one after it is a line here, in order, naming its number and its variable. A line is the whole of registering a migration:
// nothing else appends to migrations, and a test fails for a variable of type migration that is not listed.
//
// To add a migration: write its schemaNNN constant and its migration variable in a file of its own, and add one line at the end of
// the list. Two branches that each add a migration meet in this list, on the same line, and one of them has to renumber: a
// duplicate or a gap is refused when the engine starts and by TestMigrationListRefusesADuplicateAGapAndADisorder, never silently.
// Never renumber or reorder a line that has shipped (TestMigrationListEqualsWhatTheOldRegistrationProduced).

// listedMigration is one line of the list.
type listedMigration struct {
	schema int
	m      migration
}

// migrations are applied in order, once each: the first block and the list.
var migrations = mustAssembleMigrations(firstMigrations, migrationList)

// migrationList is every migration after the first block, numbered: the startup list with the online ones (online_list.go) among them.
var migrationList = mergeOnline(startupList, onlineList)

// startupList is every migration of the first kind after the first block, numbered.
var startupList = []listedMigration{
	{schemaFlow, migrationFlow},                           // 24
	{schemaCache, cacheBuildMigration},                    // 25
	{schemaForge, forgeMigration},                         // 26
	{schemaParity2, migrationParity2},                     // 27
	{schemaStandIn28, standIn28Migration},                 // 28
	{schemaVariables, variablesMigration},                 // 29
	{schemaMirror, mirrorMigration},                       // 30
	{schemaSSH, sshMigration},                             // 31
	{schemaRollback, rollbackMigration},                   // 32
	{schemaPulls, pullsMigration},                         // 33
	{schemaEncryption, encryptionMigration},               // 34
	{schemaCacheTrust, cacheTrustMigration},               // 35
	{schemaAccounts, accountsMigration},                   // 36
	{schemaQueues, queuesMigration},                       // 37
	{schemaDelivery, deliveryMigration},                   // 38
	{schemaArchive, archiveMigration},                     // 39
	{schemaRegistry, registryMigration},                   // 40
	{schemaToggles, togglesMigration},                     // 41
	{schemaEvents, eventsMigration},                       // 42
	{schemaReview, reviewMigration},                       // 43
	{schemaDebrief, debriefMigration},                     // 44
	{schemaStandings, standingsMigration},                 // 45
	{schemaReleases, releasesMigration},                   // 46
	{schemaGraph, graphMigration},                         // 47
	{schemaConfigAsCode, configAsCodeMigration},           // 48
	{schemaFleet, fleetMigration},                         // 49
	{schemaWork, workMigration},                           // 50
	{schemaOrganize, organizeMigration},                   // 51
	{schemaWall, wallMigration},                           // 52
	{schemaInspect, inspectMigration},                     // 53
	{schemaUsage, usageMigration},                         // 54
	{schemaNarrow, narrowMigration},                       // 55
	{schemaOutside, outsideMigration},                     // 56
	{schemaHosts, hostsMigration},                         // 57
	{schemaTagRules, tagRulesMigration},                   // 58
	{schemaBadges, badgesMigration},                       // 59
	{schemaNotices, noticesMigration},                     // 60
	{schemaSigning, signingMigration},                     // 61
	{schemaSizing, sizingMigration},                       // 62
	{schemaCustomSteps, customStepsMigration},             // 63
	{schemaForks, forksMigration},                         // 64
	{schemaForkPulls, forkPullsMigration},                 // 65
	{schemaTrash, trashMigration},                         // 66
	{schemaOverview, overviewMigration},                   // 67
	{schemaWorkExtras, workExtrasMigration},               // 68
	{schemaPipelineFiles, pipelineFilesMigration},         // 69
	{schemaPushPipelines, pushPipelinesMigration},         // 70
	{schemaExpressions, expressionsMigration},             // 71
	{schemaOutsideHooks, outsideHooksMigration},           // 72
	{schemaSourceAdapters, sourceAdaptersMigration},       // 73
	{schemaHistory, historyMigration},                     // 74
	{schemaAuditChain, auditChainMigration},               // 75
	{schemaDashboards, dashboardsMigration},               // 76
	{schemaInventory, inventoryMigration},                 // 77
	{schemaCMDBConnection, cmdbConnectionMigration},       // 78
	{schemaChangesIncidents, changesIncidentsMigration},   // 79
	{schemaWallSettings, wallSettingsMigration},           // 80
	{schemaAppConfig, appConfigMigration},                 // 81
	{schemaWallGit, wallGitMigration},                     // 82
	{schemaChanges, changesMigration},                     // 83
	{schemaChangeClearance, changeClearanceMigration},     // 84
	{schemaIncidents, incidentsMigration},                 // 85
	{schemaChangeFreezes, changeFreezesMigration},         // 86
	{schemaWallGitRules, wallGitRulesMigration},           // 87
	{schemaWallPulls, wallPullsMigration},                 // 88
	{schemaWallRestOfGit, wallRestOfGitMigration},         // 89
	{schemaWallRunnersCaches, wallRunnersCachesMigration}, // 90
	{schemaCredentialSource, credentialSourceMigration},   // 91
	{schemaPathBases, pathBasesMigration},                 // 92
	{schemaWorkWall, workWallMigration},                   // 93
	{schemaLedger, ledgerMigration},                       // 94
	{schemaJobs, jobsMigration},                           // 95
	{schemaHardening, hardeningMigration},                 // 96
}

// assembleMigrations joins the first block and the list into the migrations, checking that the list is numbered in a row from the
// end of the first block: a number listed twice, or a number missing (which is also what a line out of order is), is an error naming it.
func assembleMigrations(first []migration, list []listedMigration) ([]migration, error) {
	out := append([]migration(nil), first...)
	prev := len(first)
	seen := map[int]bool{}
	for i := 1; i <= len(first); i++ {
		seen[i] = true
	}
	for _, l := range list {
		switch {
		case l.schema < 1:
			return nil, fmt.Errorf("a migration is numbered %d", l.schema)
		case seen[l.schema]:
			return nil, fmt.Errorf("migration %d is listed twice (two branches took the same number: renumber the later one)", l.schema)
		case l.schema > prev+1:
			return nil, fmt.Errorf("migration %d is missing: the list goes from %d to %d", prev+1, prev, l.schema)
		}
		seen[l.schema] = true
		prev = l.schema
		out = append(out, l.m)
	}
	return out, nil
}

// mustAssembleMigrations is assembleMigrations for the build's own list: one that is not numbered in a row is a mistake in the
// source, found when the engine is first used and not by a database that skipped a migration.
func mustAssembleMigrations(first []migration, list []listedMigration) []migration {
	out, err := assembleMigrations(first, list)
	if err != nil {
		panic("internal/engine/migrations_list.go: " + err.Error())
	}
	return out
}
