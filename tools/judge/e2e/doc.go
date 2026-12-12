// Package e2e holds the end-to-end tests of the judge (tools/judge/cmd): the real binary, built once, judges fixture
// repositories, every scenario side by side against that one read-only build. The escape scenarios use a lite fixture
// (a trivial gate list and one small Go package); one scenario uses the full gate list of this repository. A
// comparison test runs scripts/ci/judge.sh and this judge on the same fixtures and requires the same exit status.
//
// Every test of the shell judge has an equivalent here or in a package of the judge. Where the shell test checks a
// detection that the Go judge makes impossible instead (the source of a gate is read-only, every gate has a fresh
// tree and fresh caches, and processes live in a process namespace), the equivalent test proves the impossibility.
//
//	shell judge test (tools/gates)                                        Go judge test
//	TestJudgePassesAChangeThatKeepsTheGates                               e2e TestJudge/clean
//	TestJudgeRefusesAChangeThatBreaksTheGates                             e2e TestJudge/failing-gate
//	TestJudgeIgnoresTheChangesOwnGateFiles (8 attacks)                    e2e TestJudge/own-gate-files/*
//	TestJudgeCleansTheEnvironment                                         gate TestEnvironmentIsFixed, e2e TestJudge/environment
//	TestJudgeRefusesFilesThatWouldSteerTheBase                            verdict TestRefusedInputs, e2e TestJudge/refused-input
//	TestJudgeRefusesASymlink                                              verdict TestRefusedInputs
//	TestJudgeRequiresTheOwnerForProtectedPaths                            e2e TestJudge/protected
//	TestJudgeAlsoRunsTheChangesOwnGates                                   e2e TestJudge/own-gates-fail
//	TestJudgeAsksForTheOwnerWhenGoModLinesChange                          verdict TestModFindings, e2e TestJudge/go-line
//	TestJudgeTreatsTheIntroductionOfTheJudgeAsABootstrap                  e2e TestJudge/bootstrap
//	TestJudgeRefusesAHistoryItCannotTrust                                 export TestCheckRefusesAHistoryItCannotTrust
//	TestJudgeRefusesABaseWithNoProtectedList                              verdict TestParseProtected
//	TestJudgeRefusesAPathWithANewline                                     verdict TestRefusedInputs
//	TestJudgeFixesTheShellOnTheCommandLine                                gate TestEnvironmentIsFixed
//	TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun     gate TestIntact, e2e TestJudge/rewrite-protected/*
//	TestJudgeKeepsItsStateOutOfTheRunsReach                               e2e TestJudge/state-out-of-reach
//	TestJudgeLeavesNothingRunningAfterwards                               sandbox TestNothingOutlivesTheCommand, e2e TestJudge/leftover-process
//	TestJudgeRefusesAChangeThatReplacesAGateTool                          e2e TestJudge/replace-tool
//	TestJudgeRefusesWhatWouldSteerTheGateTools                            verdict TestRefusedInputs
//	TestJudgeCountsModeAndRenamesOfProtectedPaths                         verdict TestChanged, e2e TestJudge/mode-and-renames/*
//	TestJudgeRefusesABinDirectory                                         verdict TestRefusedInputs
//	TestJudgeRefusesAChangeThatEditsTheModuleCache                        e2e TestJudge/module-cache (restored)
//	TestJudgeRefusesAChangeThatRemovesTheExecuteBitOfAProtectedFile       gate TestIntact
//	TestJudgeRefusesAChangeThatDamagesTheRepositoryItReadsFrom            e2e TestJudge/damage-repository
//	TestJudgeGivesEachRunACacheOfItsOwn                                   e2e TestJudge/cache-of-its-own
//	TestJudgeRefusesAProtectedListItCannotReadWhole                       verdict TestParseProtected
//	TestJudgeStatusFourForAChangeThatNeedsItsOwnExtension                 verdict TestDecide, e2e TestJudge/despite
//	TestJudgeStatusFourHasNoOtherWayIn                                    verdict TestDecide, e2e TestJudge/despite-edges/*
//	TestJudgeProbeSaysWhetherAProtectedPathDiffersFromTheMergeBase        e2e TestJudge/probe/*
//	TestJudgeE2EGateSkipsOnlyWhenItIsSureNothingProtectedChanged          stays with scripts/ci/judge-e2e.sh until the swap
//	TestJudgeOwnerViewShowsEverythingAHostileChangeDid                    e2e TestJudge/hostile-owner-view
//	TestJudgeChecksTheToolsAgainAfterTheChangesOwnRun                     e2e TestJudge/own-run-tools
//	TestJudgeFindsAProcessThatLeftItsSession                              sandbox TestNothingOutlivesTheCommand, e2e TestJudge/leftover-process
//	TestJudgeOwnerViewNeverPrintsChangeBytesRaw                           verdict TestVisible, e2e TestJudge/raw-bytes
//	TestJudgeToolchainCannotBeOverwrittenByTheChange                      e2e TestJudge/toolchain-overwrite
//	TestJudgeUsesMainsToolchainWhateverTheChangeNames                     e2e TestJudge/go-line
//	TestJudgeNeverRunsAToolchainPlantedInAModuleCache                     e2e TestJudge/planted-toolchain
//	TestJudgeNeverStartsAProgramFromAGitConfigARunWrote                   e2e TestJudge/git-config
//	TestJudgeNeverRunsAGoCommandOnWhatARunWrote                           e2e TestJudge/go-on-run-output
//	TestJudgeLetsNoRunPoisonTheNext                                       e2e TestJudge/no-poison
//	TestJudgeNamesTheCommitUnderTestToTheGates                            e2e TestJudge/commit-named
//	TestJudgeNeverSourcesAFileOfTheChangeToFindTheDatabase                e2e TestJudge/database-address
//	TestJudgeStopsAtTheFirstGateThatChangedAProtectedFile                 gate TestRunnerStopsAtTheFirstTouch
//	TestJudgeReportsAComparisonThatCouldNotReadTheTreesAsItsOwnFailure    verdict TestCompare, e2e TestJudge/compare-read-error
//	archtest TestJudgeAfterARunTouchesNothingARunCouldHaveWritten         e2e TestOnlyTheSandboxRunsWhatARunWrote
//	judge-e2e scenario readme (full gate list)                            e2e TestJudgeFullGateList
//	judge-e2e scenarios protected, failing, attack, program, after       e2e TestJudge/protected, failing, attack, program, after
//
// Added, which the shell judge's tests lacked: e2e TestJudge/module-cache-from-git (go.mod and go.sum for the check
// after each gate come from Git, so a gate that rewrites them in its tree changes nothing), e2e TestJudge/sqlc-inline-plugin
// (an sqlc configuration that names a plugin in inline YAML is never run outside a sandbox and reaches the owner),
// sandbox TestNoNetwork, sandbox TestSourceIsReadOnly, database TestEachRunHasItsOwnServer.
package e2e
