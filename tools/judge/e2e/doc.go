// Package e2e holds the end-to-end tests of the judge (tools/judge/cmd): the real binary, built once, judges fixture
// repositories, every scenario side by side against that one read-only build. The escape scenarios use a lite fixture
// (a trivial gate list and one small Go package); one scenario uses the full gate list of this repository. A
// comparison test runs scripts/ci/judge.sh and this judge on the same fixtures and requires the same exit status.
// The tests of the real sandbox and of the real database server are here too: this package is the daily gate
// judge-go-e2e, where bwrap and the pinned server's files (LAUNCHWAY_JUDGE_POSTGRES) must be present; the packages of
// the judge test their logic with fakes in the test gate.
//
// Every test of the shell judge has an equivalent here or in a package of the judge. Where the shell test checks a
// detection that the Go judge makes impossible instead (the source of a gate is read-only outside web/, every gate has a fresh
// tree and fresh caches, and processes live in a process namespace), the equivalent test proves the impossibility.
//
//	shell judge test (tools/gates)                                      Go judge test
//	TestJudgePassesAChangeThatKeepsTheGates                             e2e TestJudge/clean
//	TestJudgeRefusesAChangeThatBreaksTheGates                           e2e TestJudge/failing-gate
//	TestJudgeIgnoresTheChangesOwnGateFiles (8 attacks)                  e2e TestJudge/own-gate-files/* (status 1 or 4, never a pass)
//	TestJudgeCleansTheEnvironment                                       gate TestEnvironmentIsFixed, e2e TestJudge/environment
//	TestJudgeRefusesFilesThatWouldSteerTheBase                          verdict TestRefusedInputs, e2e TestJudge/refused-input/*
//	TestJudgeRefusesASymlink                                            e2e TestJudge/refused-input/a symlink
//	TestJudgeRequiresTheOwnerForProtectedPaths                          e2e TestJudge/protected
//	TestJudgeAlsoRunsTheChangesOwnGates                                 e2e TestJudge/own-gates-fail
//	TestJudgeAsksForTheOwnerWhenGoModLinesChange                        verdict TestModFindings, e2e TestJudge/go-line-lower
//	TestJudgeTreatsTheIntroductionOfTheJudgeAsABootstrap                e2e TestJudge/bootstrap
//	TestJudgeRefusesAHistoryItCannotTrust                               export TestCheckRefusesAHistoryItCannotTrust
//	TestJudgeRefusesABaseWithNoProtectedList                            verdict TestParseProtected, e2e TestJudge/protected-list/no list
//	TestJudgeRefusesAPathWithANewline                                   verdict TestNewlineInAPath, e2e TestJudge/refused-input/odd-name.txt
//	TestJudgeFixesTheShellOnTheCommandLine                              gate TestEnvironmentIsFixed, e2e TestJudge/fixed-shell
//	TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun   gate TestIntact, e2e TestJudge/rewrite-protected/* (the write fails)
//	TestJudgeKeepsItsStateOutOfTheRunsReach                             e2e TestJudge/state-out-of-reach
//	TestJudgeLeavesNothingRunningAfterwards                             e2e TestSandboxNothingOutlivesTheCommand, TestJudge/leftover-process/*
//	TestJudgeRefusesAChangeThatReplacesAGateTool                        e2e TestJudge/replace-tool (the write fails)
//	TestJudgeRefusesWhatWouldSteerTheGateTools                          verdict TestRefusedInputs, e2e TestJudge/refused-input/*
//	TestJudgeCountsModeAndRenamesOfProtectedPaths                       verdict TestChanged, e2e TestJudge/mode-and-renames/*
//	TestJudgeRefusesABinDirectory                                       e2e TestJudge/refused-input/a bin directory
//	TestJudgeRefusesAChangeThatEditsTheModuleCache                      gate TestModulesAreVerifiedFromGitAfterEachGate, e2e TestJudgeModuleCache
//	TestJudgeRefusesAChangeThatRemovesTheExecuteBitOfAProtectedFile     gate TestIntact, e2e TestJudge/rewrite-protected/the execute bit removed
//	TestJudgeRefusesAChangeThatDamagesTheRepositoryItReadsFrom          export TestOpenCopiesTheHistoryAndNeverReadsTheSourceAgain, e2e TestJudge/rewrite-protected/the repository it reads damaged
//	TestJudgeGivesEachRunACacheOfItsOwn                                 e2e TestJudge/cache-of-its-own
//	TestJudgeRefusesAProtectedListItCannotReadWhole                     verdict TestParseProtected, e2e TestJudge/protected-list/*
//	TestJudgeStatusFourForAChangeThatNeedsItsOwnExtension               verdict TestDecide, e2e TestJudge/despite
//	TestJudgeStatusFourHasNoOtherWayIn                                  verdict TestDecide, e2e TestJudge/despite-edges/*
//	TestJudgeProbeSaysWhetherAProtectedPathDiffersFromTheMergeBase      export TestWorkingTreeOfTheProbe, e2e TestJudge/probe/*
//	TestJudgeE2EGateSkipsOnlyWhenItIsSureNothingProtectedChanged        stays with scripts/ci/judge-e2e.sh until the swap
//	TestJudgeOwnerViewShowsEverythingAHostileChangeDid                  verdict TestOwnerView, e2e TestJudge/hostile-owner-view
//	TestJudgeChecksTheToolsAgainAfterTheChangesOwnRun                   gate TestOwnRunHasAWritableCopyOfTheTools, e2e TestJudge/own-run-tools
//	TestJudgeFindsAProcessThatLeftItsSession                            e2e TestSandboxNothingOutlivesTheCommand, TestJudge/leftover-process/*
//	TestJudgeOwnerViewNeverPrintsChangeBytesRaw                         verdict TestVisible, e2e TestJudge/raw-bytes
//	TestJudgeToolchainCannotBeOverwrittenByTheChange                    gate TestTheChecksAfterAGateRun, e2e TestJudge/toolchain-overwrite
//	TestJudgeUsesMainsToolchainWhateverTheChangeNames                   e2e TestJudge/go-line-lower, go-line-higher
//	TestJudgeNeverRunsAToolchainPlantedInAModuleCache                   gate TestEnvironmentIsFixed (GOTOOLCHAIN=local), e2e TestJudge/cache-of-its-own, go-line-higher
//	TestJudgeNeverStartsAProgramFromAGitConfigARunWrote                 export TestOpenCopiesTheHistoryAndNeverReadsTheSourceAgain, e2e TestJudge/rewrite-protected/the repository it reads damaged
//	TestJudgeNeverRunsAGoCommandOnWhatARunWrote                         gate TestModulesAreVerifiedFromGitAfterEachGate
//	TestJudgeLetsNoRunPoisonTheNext                                     e2e TestJudge/cache-of-its-own
//	TestJudgeNamesTheCommitUnderTestToTheGates                          e2e TestJudge/commit-named
//	TestJudgeNeverSourcesAFileOfTheChangeToFindTheDatabase              database TestAServerIsTheRunsOwn, e2e TestJudgeDatabase
//	TestJudgeStopsAtTheFirstGateThatChangedAProtectedFile               gate TestRunnerStopsAtTheFirstTouch
//	TestJudgeReportsAComparisonThatCouldNotReadTheTreesAsItsOwnFailure  verdict TestCompare, TestDecide
//	archtest TestJudgeAfterARunTouchesNothingARunCouldHaveWritten       gate TestIntact, TestModulesAreVerifiedFromGitAfterEachGate
//	judge-e2e scenario readme (full gate list)                          e2e TestJudgeFullGateList
//	judge-e2e scenarios protected, failing, attack, after               e2e TestJudge/protected, failing-gate, own-gate-files/*, leftover-process/*, rewrite-protected/*
//	judge-e2e scenario program                                          e2e TestDatabaseAProgramRunsInTheServersSandbox (on the server, not through a fixture's gate)
//
// Added, which the shell judge's tests lacked: e2e TestJudgeModuleCache/an edited module and a go.sum to match (go.mod
// and go.sum for the check after each gate come from Git, so a run that rewrites them changes nothing),
// e2e TestJudge/sqlc-inline-plugin (an sqlc configuration naming a plugin in inline YAML reaches the owner and runs
// only in a sandbox), e2e TestBothJudgesAgree, TestSandboxNoNetwork, TestSandboxSourceIsReadOnly,
// TestSandboxTheNetworkHasTheHostsResolver, gate TestOnlyTheDeclaredGatesHaveTheNetwork, database TestAServerIsTheRunsOwn,
// e2e TestDatabaseServerProcess (the pinned server: socket only, scram, the run's password), TestJudgeKilledLeavesNoServer
// (SIGKILL of the judge leaves no server process), TestSandboxMemoryLimit, TestSandboxProcessLimit, TestSandboxDiskLimit
// (a sandbox past a limit is ended and the result names the limit; the shell judge limited only its container server).
//
// Where the two judges differ on purpose (each is safe: TestJudge/source-write-fails-the-gate shows a gate whose work
// needs the write fails, and verdict TestAFailedBaseIsNeverAPassOrAPlainApproval that a failed base is only ever 1 or 4): a run that rewrites a protected file or a gate tool fails the shell judge's
// integrity check (status 1); here the write itself fails, the tree stays the base's, and the gates judge it as it is.
// The comparison of the protected files runs in the judge itself, so it always runs, and a change that fails the
// base's gates only because it extends the protected set reaches the owner (status 4) whether or not the base holds
// tools/protect.
package e2e
