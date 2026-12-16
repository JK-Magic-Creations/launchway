---
title: "Git server transport"
level: architecture
status: in-development
branch: gitserver1
question: "How does a Git server keep repository data and serve clone, fetch and push over smart HTTP, and what must hold before and while it runs Git?"
---

# Git server transport

**Question.** How does a Git server keep repository data and serve clone, fetch and push over smart HTTP, and what must hold before and while it runs Git?

::: warning In development
The transport's listener, routes, runner and gate rules are built in `modules/git/role` and the server can serve them on `-git-listen`, which is off unless an address is given. It serves nothing yet: it is deny-all. The kernel door that resolves names, checks visibility and records pushes is the next piece, and until it lands addressing is by repository id only. Nothing writes the visibility projection, so no repository is public: every fetch answers 404 or 401, and every push answers 401. A push that is accepted is not yet recorded in the ledger, and refs are not recorded in the database (see [known limits](#known-limits)).
:::

**Up:** [Git hosting](index.md#git-servers) · [Server roles and placement](../index.md)  
**Down:** [Git access and integration](access.md)

## Problem and scope

A Git server holds repository data and serves clone and push. It may run inside the server process, on its own host, or on the customer's side, so it cannot read the main server's database or trust the address it is called by. It decides nothing about who may do what: the main server holds records and permissions. The transport core is the part that stays the same in every placement: where a repository lives on disk, how a request is checked and bounded before Git sees it, how Git is run, and what is reported afterward.

In scope: storage of repositories under a directory, the smart HTTP protocol (the list of refs, fetch and push; protocol version 2 for fetch, and the version 0 and 1 framing for push, which has no version 2), limits, the question put to the caller before any repository is read, the notice after a push, and running Git. Out of scope: how the caller answers the question (the credentials and permissions of [Git access](access.md)), the rules a push is judged by and the commit of its refs ([Git hosting](index.md#push-path)), SSH, and the role's connection to the main server.

| Who | What they get |
|---|---|
| A person with Git | `git clone`, `git fetch` and `git push` over HTTPS, with protocol version 2 for fetch by default (a push uses the version 0 framing, as Git has no version 2 for push), partial and shallow clones, and a refusal that says what is wrong and what to do. |
| The main server (or the code in front of this one) | Two questions it answers (may this caller do this to this repository; a note after each push) and one it asks (does this repository exist here), with no permission system on the Git server's side. |
| An operator | Every limit as a setting, every request counted by how it ended, and Git run from a fixed environment, with a configuration the server wrote, whatever the repository holds. |

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| GSV-1 | A repository is stored by the id of its Organization and its own id, never by name, in a path made only of two UUIDs in one canonical form and fixed names, so a rename moves nothing and no text a person wrote is part of a path. A repository is made whole or not at all, in a format (hash and ref storage) that is given to Git explicitly and recorded in its configuration, and is gone from its address when `Delete` returns. | `Storage.path`, `Storage.CreateFormat`, `Storage.Delete` | `TestARepositoryIsKeptUnderTheIdsOfItsOrganizationAndItselfAndNeverItsName`, `TestCreateExistsAndDeleteAnswerForEachRepositoryAlone`, `TestAnIdThatIsNotAUUIDOrIsZeroReachesNoDirectory`, `TestARepositoryInEachFormatIsServedEndToEndWithIdsOfItsOwnLength` |
| GSV-2 | One Organization cannot reach another's repository through the address, even when the caller's authorizer allows everything: the same repository id in two Organizations is two repositories, and an address that names another place, in another form, with a parent segment or with an escaped separator reaches nothing. An address is refused before anyone is asked about it unless it is spelled the way the server writes it. | The address is parsed to two canonical UUIDs and the path is made from both; `parse` refuses escapes | `TestOneOrganizationCannotReachAnothersRepositoryThroughThePath`, `TestTheSameRepositoryIdInTwoOrganizationsIsTwoRepositories`, `TestAddressesThatTryToLeaveTheirPlaceReachNothing`, `TestAddressesNotSpelledTheWayTheServerWritesThemAreRefusedBeforeRouting`, `TestTheServerBehindARealServeMuxServesGitAndRefusesTheSameSpellings` |
| GSV-3 | Git is not run, and no repository is opened, before the `Authorizer` has answered allow. An authorizer that fails, blocks past the request's time, or answers with anything but allow, deny or not found refuses the request without saying why. There is no setting that serves a request unasked. | `Server.serve`; `bounded`; `Config` has no field that skips the question | `TestAnAuthorizerThatFailsOrAnswersNothingRefusesWithoutSayingWhy`, `TestTheAuthorizerIsAskedWhatTheRequestDoesAndNotMoreThanOnce`, `TestAnAuthorizerThatBlocksCannotHoldARequestPastItsTime` |
| GSV-4 | A caller who has not signed in is given one answer, a request to sign in, for a private repository, a missing one and a push to a public one, and a signed-in caller who may not read a repository is given the answer for a missing one. A caller who can read and not write is told so. Nothing in the answer names the repository. A refusal of a transfer (the POST of a fetch or a push) is sent as a 200 whose body is Git's own error, because Git shows only that; this includes the not-found answer to a signed-in caller. | `Server.answerNotAllowed`, `Server.refuseTransfer`, and the contract of `Verdict` | `TestAnAnonymousCallerIsAnsweredAlikeForAPrivateRepositoryAndAMissingOne`, `TestAnAnonymousWriteToAPublicRepositoryIsAskedToSignInLikeAnyOtherRefusal`, `TestASignedInCallerIsAnsweredAlikeForARepositoryTheyMayNotReadAndAMissingOne`, `TestAReaderWhoPushesIsToldTheyMayReadButNotWrite`, `TestCloningAMissingRepositoryIsRefusedExactlyAsADeniedOneIs` |
| GSV-5 | Git runs from an absolute path, of a release no older than the minimum, with an environment of a fixed list of names, none inherited, and with command-line settings that no configuration of the repository can override: no hook of any event runs, whether it is in the hooks directory or defined in configuration; nothing is run for a file-system monitor, a signature, a transport, a pack, an askpass or the refs of an alternate; no object is fetched on a request and no transport protocol is allowed; objects received by a push are checked; only the supported filters are served; and nothing runs in the background after a push. A bare repository is found only where Git is told it is. | `gitCommand`, `pinnedConfig`, `hookEvents`, `Storage.checkVersion` | `TestThePinnedSettingsAloneStopConfiguredHooksAndProgramsEvenIfTheConfigurationWereServed`, `TestAHookDefinedInConfigurationNeverRunsForAnyEventUnderThePinnedSettings`, `TestEveryHookEventTheGitProgramKnowsIsSwitchedOff`, `TestGitIsGivenAFixedEnvironmentAndFixedSettingsAndNothingOfTheServersOwn`, `TestOnlyTheSupportedFiltersAreServed`, `TestEverySubcommandTheServerRunsWorksWhereBareRepositoriesMustBeNamed`, `TestAGitOlderThanTheMinimumIsRefusedWhenTheStorageIsOpened` |
| GSV-6 | A repository is served only if its configuration is, byte for byte, the file the server writes for its format, its private service-owned directories have the expected owner and mode and are not links, and nothing in its directory sends Git elsewhere. That includes receive-pack's nested and suffixed fallback candidates, redirecting entries, alternates, grafts, and a link anywhere in a bounded walk of the repository. Anything that cannot be looked at is refused, not read as absent. The check is made when a request takes its lease and again immediately before every run of Git. Imports and restores must use a server-owned path that re-creates and checks this layout. | `Storage.checkRoots`, `Storage.inspect`, `Server.recheck` | `TestARepositoryWhoseConfigurationIsNotTheOneTheServerWroteIsNotServedAndNothingRuns`, `TestEachKindOfRepositoryConfigurationThatCouldWeakenGitIsRefused`, `TestAConfigurationThatIsNotByteForByteTheServersIsRefusedHoweverHarmless`, `TestEverythingThatWouldSendGitElsewhereIsRefused`, `TestADirectoryAboveARepositoryThatIsALinkIsNotFollowed`, `TestARepositoryThatRedirectsGitToAnotherOneIsNotServedAndTheOtherIsNotChanged`, `TestASymlinkedHousekeepingDirectoryIsRefusedWhenStorageOpens`, `TestANestedSymlinkInGitMetadataIsRefused`, `TestAGitFallbackCandidateBesideTheRepositoryIsRefused`, `TestAFileWhereADirectoryBelongsIsNotAMissingRepository`, `TestAFailureToLookIsNotAnAbsence`, `TestAnUnknownExtensionStopsGitItselfBecauseTheFormatVersionIsOne` |
| GSV-7 | A request is bound to the repository generation it was authorized for. It takes a lease before it waits for its turn; `Delete` retires the path and ends every lease. The key stays reserved until every old start and process has actually drained, even after Delete's wait expires, so a paused runner cannot open a replacement under the same ids. A directory put in the place by anything else is refused by the check before Git starts. | `Storage.acquire`, `Storage.move`, `Storage.publish`, `lease`, `Storage.Delete` | `TestARequestThatWaitedForItsTurnIsNotServedFromARepositoryMadeAfterItWasDeleted`, `TestADeleteTimeoutDoesNotLetANewGenerationOpenBehindAPausedRunner`, `TestAnotherDirectoryInThePlaceOfTheRepositoryWhileARequestWaitsIsNotServed`, `TestALeaseEndsWhenItsRepositoryIsDeletedAndDeleteWaitsForThoseThatHoldOne`, `TestADeleteEndsARequestThatIsRunningGitOnTheRepository` |
| GSV-8 | What Git is given of a push is what the server read, checked and framed itself: every ref name follows the rules of `git check-ref-format` under `refs/`, every object id is lower-case hex of the repository's length, a ref is named once, and a NUL is accepted only after the name of the first command. A name the server judges and a name Git updates are therefore one name. Only the capabilities the server understands are passed on, and `side-band-64k` is the only sideband. | `readPushRequest`, `pushRequest.encode`, `validRefName` | `TestANameThatGitWouldReadDifferentlyFromTheServerIsRefused`, `TestAProtectedRefCannotMoveByAMultiRefPushWhateverWayItsNameIsSpelled`, `TestOnlySideBand64kMeansSidebandAndOnlyKnownCapabilitiesArePassedOn`, `TestRefNameRulesAgreeWithGitCheckRefFormat`, `TestThePushRequestIsReadUpToItsFlushAndTheRestIsLeftAlone` |
| GSV-9 | Everything a client controls is bounded before refs can change. A push is read to its end, the checksum of a gzip body included, into a file under the storage's own staging directory, before Git is started; a request that is over its limit, not valid gzip, or cut short moves nothing. A fetch is read to its end after Git is done, and one that was not valid to its end is not reported as served and its answer is cut short. The first packet of a body must be a packet; the protocol header passes on only a version number from a closed set; a credential in the address is refused; the dumb protocol is refused. | `Server.receive`, `Server.fetch`, `capReader`, `checkProtocol` | `TestAPushWhoseRequestIsNotValidToItsEndMovesNothing`, `TestAFetchWhoseRequestIsNotValidToItsEndIsNotReportedAsServed`, `TestAPushIsHeldInAFileOfTheStoragesOwnAndGitReadsItFromThere`, `TestADeclaredLengthOverTheLimitIsRefusedBeforeAnythingIsRead`, `TestAGzipBodyThatInflatesPastTheLimitIsRefused`, `TestMalformedRequestsAreRefusedAndRunNoGit`, `TestTheProtocolHeaderPassesOnOnlyAVersionNumber` |
| GSV-10 | A refusal for size, time, load or rule says which limit, what it is and what to do, in words Git shows the person, and a push stopped for size or for a body that is not valid changes nothing. | `refuseTransfer`, the messages of `Server` | `TestAPushOverTheLimitIsRefusedInWordsThatNameTheLimitAndNothingChanges`, `TestTheGateRefusesAPushInWordsBeforeAnythingIsStored` |
| GSV-11 | The request's total time starts before anyone is asked about it. Transfer reads and writes use the idle time or total-time end, whichever is sooner; an early refusal also closes HTTP/1 and expires the final body-drain read deadline, so an unsent body cannot hold the connection. Shutdown is linked to authorize, fetch and staging as well as push work. A callback that ignores cancellation may outlive its request, but its bounded slot is held until it actually exits and `Wait` drains it. A cut-short answer is cut by the connection's write deadline over HTTP/1 and HTTP/2. | `Server.serve`, `Server.bindRequest`, `Server.bounded`, `deadlines`, `guard`, `Server.finish`, `Server.Wait` | `TestADeadlineIsNeverLaterThanTheEndOfTheTotalTime`, `TestASlowUploadIsEndedByTheIdleTimeAndATrickleByTheTotalTime`, `TestAResponseThatCannotBeWrittenIsEndedByTheIdleTimeAndByTheTotalTimeWhicheverComesFirst`, `TestAGateThatBlocksIsEndedByTheRequestsTimeWhetherOrNotItHeedsItsContext`, `TestARefusedHTTP1RequestDoesNotWaitForItsUnsentBody`, `TestShutdownDuringStagingEndsTheRequestBeforeWaitReturns`, `TestAnAbandonedCallbackStaysCountedAndBoundedUntilItExits`, `TestACutShortAnswerIsAnErrorToAClientOverHTTP1AndHTTP2Alike`, `TestATransferThatMakesNoProgressIsEndedByTheIdleWatchAndNotBeforeAnyBytesMoveItsClockOn`, `TestATransferThatOutlastsItsTimeLimitIsEndedAndToldWhy` |
| GSV-12 | The work a flood can cause is bounded before it is paid for: the requests waiting to run are capped before the authorizer is asked; a caller's requests are limited by rate, by address (the socket peer's, or a forwarded address only through a trusted proxy that is set) before anyone is asked and by caller after; the number of Git processes at once and one caller's share are limited, and a request past a share is refused with a hint to retry. The headers of a request are bounded by the settings `ConfigureHTTP` gives the HTTP server. | `limiter`, `clientAddress`, `Server.ConfigureHTTP` | `TestRequestsPastThePendingBoundAreRefusedBeforeTheAuthorizerIsAsked`, `TestACallerPastItsRateIsRefusedWithAHintAndOthersAreNot`, `TestAnAnonymousCallerIsKeyedOnTheSocketPeerAndAForwardedAddressIsReadOnlyFromATrustedProxy`, `TestTheClientAddressIsReadOnlyThroughTrustedProxiesFromTheRightHand`, `TestTheHTTPServerIsGivenHeaderLimitsAndNoWholeRequestTimeouts`, `TestARequestPastTheServersShareIsRefusedWithAHintAndACallerPastItsShareAtOnce`, `TestTheLimiterHoldsTheServersShareAndTheCallers` |
| GSV-13 | After a push, the `Notifier` is given what Git reported: done (a complete report, terminal flush included, acknowledged every command), refused (a complete report refused the pack or a command) or unknown (the report is incomplete, so refs may or may not have moved). An acknowledged command is not proof of a ref mutation; a no-op deletion is acknowledged too. The report is read whether or not the client remains. A runner panic completes its job as unknown, and the `Observer` gets the same state beside the outcome. The notice is not a record the server committed. | `report`, `Server.worker`, `Server.runJob`, `Server.runPush`, `streamWriter` | `TestAPushIsNoticedAsGitReportedItWhetherOrNotTheClientIsThereToHearIt`, `TestAPushWhoseReportIsLostIsNoticedAsUnknownAndNotAsDone`, `TestAPushOneOfWhoseRefsGitRefusesIsToldAsSuchInTheNoticeAndTheObservation`, `TestAReportSaysProcessSuccessPerRefRefusalOrUnknownCommitState`, `TestAnAcknowledgedNoOpDeletionIsACommandNotAConfirmedChange`, `TestARunnerPanicAfterHandoffCompletesTheJobAsUnknown`, `TestTheReportIsReadWithAndWithoutSidebandAndInAnyPieces`, `TestPushCloneAndFetchWorkAgainstARealGit` |
| GSV-14 | Every request is reported to the `Observer` with its transport, service, outcome, status, duration and bytes, whatever way it ended, a refusal before any Git ran included. | `Server.finish` | `TestEveryRequestIsObservedWhateverWayItEnds` |
| GSV-15 | Protocol version 2 is spoken for fetch whenever the client asks for it, and version 0 still works; a push uses the version 0 framing, since Git has no version 2 for push. A partial clone, with a filter of a supported kind, and a shallow clone are served. | `Server.fetch` passes the checked version on; `pinnedConfig` allows filters | `TestProtocolVersionTwoIsUsedByDefaultAndVersionZeroStillWorks`, `TestPartialAndShallowClonesAreServed`, `TestARefAdvertisementIsAnnouncedAsTheProtocolDemandsAndCannotBeCached` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Storage | `modules/git/role/storage.go`, `layout.go` | Make, delete and check repositories under one directory; take the lease a request holds; hold a push while it is read. |
| Server | `modules/git/role/server.go`, `transfer.go`, `stream.go`, `limiter.go`, `route.go`, `peer.go` | The smart HTTP handler, its limits and its answers. |
| Callbacks | `modules/git/role/access.go` | `Authorizer`, `Notifier`, `Gate` and `Observer`, and the types they pass. |
| Running Git | `modules/git/role/gitcmd.go`, `runner.go` | The fixed environment and settings, and the `Runner` the server's wiring supplies. |
| Protocol reading | `modules/git/role/pktline.go`, `refname.go` | The list of refs a push names, checked and framed again, and the status Git reports. |

```mermaid
%% alt: A request is parsed, counted, put to the authorizer, given a lease on its repository and a slot, and a push is read to its end before Git runs; the result is reported to the notifier and observer.
flowchart LR
  R["request"]
  P["parse address and headers"]
  C["count: pending, rate"]
  A["Authorizer: allow, deny, not found"]
  O["lease and check the repository"]
  L["take a slot"]
  G["read and check the push, Gate"]
  H["hold the push in a file"]
  X["run Git through the Runner"]
  N["Notifier, Observer"]
  R --> P --> C --> A --> O --> L --> G --> H --> X --> N
```

*Figure: nothing is read from a repository before the authorizer allows the request. A push is held in a file, read to its last byte, before Git can change a ref; a fetch goes straight to Git and is checked to its end afterward.*

## Mechanism

### Layout

A repository is kept at `<root>/repositories/<organization id>/<xx>/<repository id>.git`, where `xx` is the last two characters of the repository id (the random end of a version 7 identifier), which spreads one Organization's repositories over up to 256 directories. Beside it are `.tmp`, where a repository is made before it is moved into place, `.removed`, where a deleted one waits to be erased, `.staging`, where a push is held while it is read, and `.home`, the empty directory Git is given as its home. The root, these service directories, and every repository directory above and including a repository must be owned by the server's user, have mode `0700`, and not be links. This is checked when storage opens and before every use. Destructive renames and removals use an `os.Root` handle anchored at the verified root.

A repository is made with `git init --bare`, no template, the default branch given, and its object format and ref storage given explicitly (SHA-1 and files unless the caller asks for another; SHA-256 and reftable are served). Git's configuration file is then replaced with the server's own, which names the format version 1, bare, and both formats, so a Git that does not know an extension refuses the repository and nothing is left to a default. The format of a repository is part of its identity and does not change.

### Address

```
/{organization id}/{repository id}.git/info/refs?service=git-upload-pack
/{organization id}/{repository id}.git/info/refs?service=git-receive-pack
/{organization id}/{repository id}.git/git-upload-pack
/{organization id}/{repository id}.git/git-receive-pack
```

Both ids are lower-case UUIDs, and the transport is mounted at `/git`, so a person's address is `/git/{organization id}/{repository id}.git`. The address a person types names the Organization and the repository by name, and the resolution of names to ids is not wired yet: it needs a read of the module's records, which the transport does not make. Until it is, the address is the ids, and a rename changes nothing here. The transport never redirects: a path that is not the one the server writes is answered as it is. Nothing in an address needs escaping, so an escaped separator or letter, a backslash, a query that does not parse and a service named twice are refused with a 400 before routing; the server is tested behind a real `http.ServeMux`, with and without a mounting prefix. **Wiring requirement:** the public ingress must refuse a non-canonical repository path before any clean, rewrite or redirect step; it must not turn such a path into a valid one and then serve it.

### Request

1. **Parse.** The address, the method and the query. The dumb protocol is refused, and so is a credential in the address. The `Git-Protocol` header is checked and only a version number from 0 to 2 is passed on. A transfer's content type, encoding and declared length are checked. The request's total time starts here, before anyone is asked anything.
2. **Count.** The request is counted against the rate of its client address (the socket peer's) and against the number of requests waiting to run, and refused with a hint to retry when either is past its limit. The authorizer is not asked about a request that is refused here.
3. **Ask.** The `Authorizer` is given the Organization, the repository id, the operation (read for fetch and its list of refs, write for push and its list of refs), the headers that carry the credential, the socket's address, the client's address (see below) and whether the request was secure, with a context that ends with the request's time. It answers allow, deny or not found, and names the caller (empty for no one signed in). Deny and not found are answered with the same text to a caller who is not signed in (401 and a request to sign in), and not found with a 404 to one who is, unless the request is the POST of a transfer, which is answered with a 200 that carries Git's error, because Git shows only that (see `refuseTransfer`). An authorizer answers not found, not deny, for a caller who may not read the repository. The caller is then counted against the rate of its own.
4. **Lease.** The repository is checked (see below) and the request takes a lease on its generation, which it holds until it is over. A `Delete` retires the path and ends the lease. Its key cannot be published again until every old runner has actually returned, even if Delete's bounded wait has expired.
5. **Take a slot.** At most `MaxConcurrent` Git processes run at once and at most `MaxPerCaller` of them for one caller; a request waits up to `QueueWait` for a slot, and stops waiting if the repository is deleted.
6. **Read and hold (push).** The body is limited as sent and after inflating, and every read is bound by a deadline. A push's list of refs, up to the first flush packet, is read into memory (at most `MaxCommandBytes`), checked (names, ids, capabilities, duplicates) and must ask for the status of each ref; the `Gate` is given the refs and may refuse, within the receive stage's context, so its time limit, idleness, deletion and server shutdown all reach it. The rest of the request is then read to its end, the end of a gzip stream included, into a file under `.staging`. Git is given the head the server framed and the file, never the bytes of the request's head.
7. **Run.** The repository is checked once more, immediately before, and `git upload-pack` or `git receive-pack` is run in its stateless form. A fetch's request is streamed to Git as it arrives, and Git's answer is streamed out as it is written. A push is run once it is held, by one of the server's own workers (as many as there are Git processes), which are bound to the context the server was made with and not to the request, so from then on it does not stop when the client does; it ends by the request's total time, by the repository's deletion or by the server stopping. Each job has its own panic boundary and always completes, recording an uncertain result as unknown. `Server.Wait` waits for workers, request stages and callbacks that have not actually exited.
8. **Tell.** For a push, the status Git sent is read as it passes, and the `Notifier` is given what Git reported. For a fetch, the rest of the request is read to its end. The `Observer` is told how the request ended.

### Checking a repository

`Storage.inspect` is the one place that decides whether a directory is served, and `Storage.CreateFormat` passes through it too. A repository is served only if:

- its `config` is, byte for byte, one of the files the server writes (one per format), and is not a link;
- it holds no `.git`, `commondir`, `gitdir`, `config.worktree`, `worktrees`, `objects/info/alternates`, `objects/info/http-alternates` or `info/grafts`;
- `HEAD`, `config`, `packed-refs` and `shallow` are ordinary files, `objects`, `refs` and the other parts Git reads are directories and no link, and `HEAD` names a branch (or, for reftable, is the stub reftable writes);
- every directory from the root to it is a real `0700` directory owned by the server's user, and the housekeeping directories pass the same check;
- a walk of the whole repository, bounded at 1,048,576 entries, finds no nested symlink in refs, packs, loose objects, reftable data or elsewhere; a repository above the bound is refused rather than only partly checked.

A failure to look at any of these that is not "nothing there" refuses the repository; it is not read as absent. A file where a directory belongs is refused. A refusal is answered with a 500 whose text says only that the repository cannot be served, and the reason is in the server's log.

Comparing the configuration with the server's own refuses every key, including keys of Git releases that do not exist yet, without a list of them: a hook defined in configuration, an include, `receive.fsck.*` and its skip list, `receive.procReceiveRefs`, `gc.recentObjectsHook`, a promisor remote, a filter or merge driver, a URL rewrite, packfile URIs, or an extension. The command-line settings stay as well (see below), since they cover what the file cannot: new defaults, environment variables and capabilities.

**Import and restore contract:** an import, restore or move from another server must go through a server-owned path that re-creates the repository layout and canonical configuration and then passes this inspection. Copying an arbitrary repository tree into the storage root is not a supported way to introduce one.

`upload-pack` has `--strict`, which the server passes, so it does not try `<path>/.git`. `receive-pack` has no strict option in Git 2.56.1: its `enter_repo(..., 0)` tries `<path>/.git`, `<path>`, `<path>.git/.git` and `<path>.git`, and can follow a `.git` file. Inspection refuses the nested entry and the whole suffixed path, which rules out both suffixed candidates. The exact canonical path and this layout check are paired with generation retention: after a delete, no candidate exists at the old address and no replacement can be published until every runner from the retired generation has drained.

### Running Git

The `Runner` is the one thing the server does not supply itself. A module may import only the kernel's surface for modules, which has no process package, and no code but the kernel's may start a process, so the Git server is given a `Runner` by its wiring. The contract a `Runner` keeps is on the type: run the program as given with exactly the environment given, in a process group of its own; kill the whole group when the context ends and not return before it has exited; return an error for a failure to start or a status other than zero. The time limits are the server's: it ends a transfer by canceling the context.

When the storage is opened, the server asks the program for its version and refuses one below 2.55.1, the first release of the line that has the switch for hooks defined in configuration and the fixes of the release that followed it. Only a plain three-part release is accepted, with an explicitly supported package revision (`-1`, `-1.fc45`) or `(Apple Git-N)` suffix; prerelease, describe and dirty-development forms are refused. The release version is recorded and available as `Storage.GitVersion`.

Git's environment is `PATH` (the directory of the binary), `HOME` and `XDG_CONFIG_HOME` (an empty directory), `TMPDIR`, `TZ`, `LC_ALL`, no system or user configuration, no prompt, `GIT_ASKPASS` set to a program that refuses, `GIT_PAGER`, no optional locks, no replace objects, no lazy fetch (`GIT_NO_LAZY_FETCH`), no transport protocol at all (`GIT_ALLOW_PROTOCOL` empty), and the checked protocol version. Nothing is inherited, so a variable of the server's shell that would change what Git runs never reaches it. A command given a repository other than by the path argument of a pack service gets it as `GIT_DIR`.

The settings on its command line beat every file. They turn off hooks by directory and, for every hook event Git knows, by event (`hook.<event>.enabled`, the only switch for a hook defined in configuration, whose name is whatever the repository says); the file-system monitor, signature programs, transport and credential helpers, and the command that lists the refs of an alternate; automatic collection and maintenance; reference-in-want; every filter but `blob:none` and `blob:limit`; and they turn on the check of objects received by a push (`receive.fsckObjects`, with `transfer.fsckObjects` also set where Git applies it). Neither fsck setting makes upload-pack check every outgoing object. `safe.bareRepository=explicit`, which is the default of Git 3.0, means a command that is given no repository finds none. A test fails if the Git program knows a hook event that is not switched off, and the list is regenerated for each Git release.

### Reporting a push

A push is read as it passes, with no hook: the list of refs at the start of the request gives each command's old and new id, and the status Git writes at the end (`unpack ok`, then `ok <ref>` or `ng <ref> <reason>` for each command) tells how Git answered it. The status is decoded from Git's output whether or not the client can still be written to, and a push that is held and running does not stop when the client leaves, so what Git reports is not lost. The notice has three states: *done* (a complete report, terminal flush included, acknowledged every command), *refused* (the pack or a command was refused) and *unknown* (the report is incomplete, so a ref may have moved or not). A sideband is read only if the client asked for `side-band-64k`.

The notice describes Git's report. An `ok` entry is a command Git acknowledged, not independent proof that a ref changed: a deletion of a ref that was already absent is acknowledged too. The notice is not a transaction record the server committed. If Git is killed after it updates a ref and before it completes the report, the notice says *unknown*, which is the truth the server has. The trusted record, written inside Git's receive before the push is acknowledged, is a later part of the [push path](index.md#push-path).

A hook point exists before Git runs: the `Gate` sees the names and ids of the refs a push asks to move, which have been checked to be the names Git will be asked to change, so it can judge a namespace, a tag that moves, the default branch or a deletion by name. The transport's `Gate` (`NewNameGate`) refuses one rule only: a push that deletes the default branch. Rules that need the objects (a non-fast-forward update, the contents of a commit, the size of a file) need a check inside Git's receive, which sees the pushed objects while they are held apart, and the `Gate` stays the early rejection.

**Force push, inside Git's receive.** A push that names the repository's default branch, which is the branch its `HEAD` names on disk, runs with `receive.denyNonFastForwards=true` on the command line. Git itself compares each old and new id against the objects of the push and refuses a non-fast-forward update, and the refusal is in its report like any other refusal. The setting is on the command line, so a repository's own configuration cannot turn it off. **Known limit:** the setting applies to every ref the push names, not only the default branch. A push that moves the default branch and also force-updates another branch refuses that other branch too, while the default branch's fast-forward still lands. A person who wants the force on the other branch makes a separate push. A push that does not name the default branch is not restricted by this setting.

### What a reader can read

Whoever may read a repository may read everything its object database holds. The transport's anonymous reader is told only whether a repository is public, through a projection on disk: the file `<root>/visibility/<organization id>/<repository id>` exists and holds the public mark when the repository is public. A private repository and a missing one get the same answer, so existence is not told. A protocol version 2 `want` is accepted for any object that exists, whether or not a ref reaches it, so hiding a ref or deleting a branch does not hide its content from a reader (a test pins this). Only what must not be readable by anyone who may read the repository belongs in a different repository.

### Over TLS

The handler does not enforce TLS and cannot: it may sit behind a proxy that ends it. Basic credentials are sent in clear text, so the wiring must serve the handler over TLS, or behind a proxy that does, and must say so to the `Authorizer` through the `Secure` field and the trusted-proxy setting. A forwarded address is read only from a peer in `TrustedProxies`, which is empty by default. The server's wiring refuses an `Authorization: Basic` header on a request that did not arrive over TLS, with a 400, before the transport runs. Behind a proxy that ends TLS the wiring sees every request as plain, so every Basic credential is refused there until the wiring reads the proxy's forwarded protocol.

The transport has its own listener, not the API's, because the API server's read timeout would end a large push. The transport sets its own limits (`ConfigureHTTP`). `cmd/server` serves it only when `-git-listen` names an address, with `-git-root` for its repositories and `-git-binary` for the Git program, which must be 2.55.1 or newer. It is off by default: it serves repository data, and nothing in this branch can write a push or a public repository through the module yet.

## Data model

The Git server holds no table. Its state is the directory above, and the records that say which repository is where are the main server's (`git.repositories.git_server_id`).

## Failure modes

| Situation | What happens | Test |
|---|---|---|
| The authorizer fails or blocks | 503, or a 504 when it passes the request's time; no detail; no Git is run | `TestAnAuthorizerThatFailsOrAnswersNothingRefusesWithoutSayingWhy`, `TestAnAuthorizerThatBlocksCannotHoldARequestPastItsTime` |
| The repository is allowed and not on this server | 404, as for any missing repository; for the POST of a transfer, a 200 that carries Git's error | `TestOneOrganizationCannotReachAnothersRepositoryThroughThePath` |
| The repository is not as the server made it | 500 with no detail in the answer; no Git is run | `TestARepositoryWhoseConfigurationIsNotTheOneTheServerWroteIsNotServedAndNothingRuns` |
| The repository is deleted while a request waits or runs | The request is ended and answered not found; Delete waits up to its drain bound, and the old key stays reserved until actual exit | `TestARequestThatWaitedForItsTurnIsNotServedFromARepositoryMadeAfterItWasDeleted`, `TestADeleteEndsARequestThatIsRunningGitOnTheRepository`, `TestADeleteTimeoutDoesNotLetANewGenerationOpenBehindAPausedRunner` |
| A push is over its size, or not valid to its end | The pusher reads the limit or the reason; nothing is changed | `TestAPushOverTheLimitIsRefusedInWordsThatNameTheLimitAndNothingChanges`, `TestAPushWhoseRequestIsNotValidToItsEndMovesNothing` |
| A fetch is not valid to its end | Its answer is cut short and the request is observed as what was wrong with it | `TestAFetchWhoseRequestIsNotValidToItsEndIsNotReportedAsServed` |
| The server is at its limit of Git processes, of requests waiting, or a caller is past a rate | 503 or 429 and a retry hint; for a caller at their share, 429 at once | `TestARequestPastTheServersShareIsRefusedWithAHintAndACallerPastItsShareAtOnce`, `TestRequestsPastThePendingBoundAreRefusedBeforeTheAuthorizerIsAsked`, `TestACallerPastItsRateIsRefusedWithAHintAndOthersAreNot` |
| A transfer stalls or outlasts its time | Whatever it is blocked on is unblocked and the process group is killed; the client is told, by a refusal in words if the answer has not begun, and by an answer cut short after | `TestASlowUploadIsEndedByTheIdleTimeAndATrickleByTheTotalTime`, `TestAResponseThatCannotBeWrittenIsEndedByTheIdleTimeAndByTheTotalTimeWhicheverComesFirst` |
| A gate blocks | Ended by the receive stage's time, idleness, deletion or shutdown, whether or not it heeds its context; no Git process starts | `TestAGateThatBlocksIsEndedByTheRequestsTimeWhetherOrNotItHeedsItsContext`, `TestDeletingARepositoryStopsItsBlockedGate` |
| A refused request declares a body but does not send it | HTTP/1 is closed and the final drain has an expired read deadline; the refusal does not wait for the body | `TestARefusedHTTP1RequestDoesNotWaitForItsUnsentBody` |
| The server stops during staging | The staged request is canceled and answered, its file is removed, and Wait drains the handler and any callback still running | `TestShutdownDuringStagingEndsTheRequestBeforeWaitReturns`, `TestAnAbandonedCallbackStaysCountedAndBoundedUntilItExits` |
| A request is not the protocol | Refused before Git runs | `TestMalformedRequestsAreRefusedAndRunNoGit` |
| The notifier fails | Logged; the push stands | not tested |
| The client leaves during a push | Before the push is held: nothing is changed. After: Git finishes, and the notice covers what it reported | `TestAPushIsNoticedAsGitReportedItWhetherOrNotTheClientIsThereToHearIt` |
| Git is killed or fails after it may have changed refs | The notice and the observation say *unknown*, with the refs; the pusher is told to check | `TestAPushWhoseReportIsLostIsNoticedAsUnknownAndNotAsDone` |

## Limits

Every limit is a field of `Limits`, a setting of the server that makes the handler. A zero value takes the default, and a negative one is refused.

| Limit | Default |
|---|---|
| List of refs (advertisement), in all, from the start of the request | 60 seconds |
| A transfer with no progress | 5 minutes |
| A transfer, in all, from the start of the request | 6 hours |
| A push request, as sent and inflated | 2 GiB |
| A fetch request, as sent and inflated | 32 MiB |
| The refs a push names, read before Git runs | 8 MiB |
| Git processes at once, and one caller's share | 32 and 16 |
| Requests waiting to run, before the authorizer is asked | 128 |
| Requests a second from one caller, and the burst | 50 and 200 |
| Wait for a slot | 30 seconds |
| Time to send the headers, with `ConfigureHTTP` | 20 seconds |
| Headers of a request, with `ConfigureHTTP` | 64 KiB |
| Standard error kept from a Git process | 64 KiB |

A push is held in a file while it is read, so the staging directory must have room for the push limit once for each Git process that may run at once: 64 GiB at the defaults, which an operator with less disk lowers by lowering either. **Known deployment limit:** the 64 GiB default is only an arithmetic bound, not free-space enforcement; before public deployment the wiring must give staging a quota or reserved capacity and monitor it.

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| The package is under `modules/git` and is given a `Runner`. | A package in the kernel that starts Git itself. | The kernel has no Git, and the rules keep process starting in one reviewed place. | The wiring of the Git server must supply a `Runner` before anything runs. |
| A repository's configuration must be the server's own, byte for byte. | A list of keys to refuse, or the pins alone. | Git adds ways to run programs from configuration from release to release, and a list is always one release behind. | A repository made by anything but the server must be given the server's configuration (an import or a restore does it as part of coming in). |
| A push is held in a file and read to its end before Git runs. | Streaming it to Git. | Git updates refs as soon as it has the pack, before it has read the end of the request, so a request that proves invalid at its last byte would already have changed them. | Disk for each push in flight, and the time to receive a push before Git starts. |
| The notice is read from Git's own answer. | A hook program in each repository. | No program of the repository runs, and no second binary is needed on the Git server. | The notice is after the fact and is Git's report, not a record: it cannot hold the acknowledgement of a push. |
| A refusal of a transfer is a successful answer that carries Git's error. | A 4xx status. | Git prints the body of a successful answer and only the status of a failed one. | A tool that is not Git must look at the content type. |
| An authorizer is asked once, in the request, with the credential's headers. | Credentials checked by this package. | The Git server has no permission system and may run apart from the one that has. | Every request waits for the authorizer's answer. |

## Verification

The tests run the real `git` binary against a test HTTP server: a push, a clone, a fetch, a protocol version 2 clone, a partial and a shallow clone, a refused push, a clone of a missing repository, an oversize push, malformed requests, a repository with hooks and configuration that name programs to run (the test fails if any runs, and a control run without the server's settings shows that the configured hook of each event does run), repositories in all four formats, and two Organizations. A push crafted by hand, with the real packs of a real client, shows that a protected ref does not move under any spelling of its name, and that a body that is invalid only at its last byte moves nothing. Slow and stalled clients, a withheld body after a refused request, a blocked response, a blocked gate and a blocked authorizer are run over real connections, and a cut-short answer is checked over HTTP/1 and HTTP/2. A runner paused between verification and process start proves a delete and recreate cannot change its generation; shutdown during staging and a runner panic after handoff prove their completion paths. Hostile storage layouts cover linked roots, housekeeping directories, fallback candidates and nested Git metadata. The idle watch is also run with a fake clock.

What is not tested: a `Runner` other than the one the tests use, a Git process killed by a limit while it is writing refs (the notice says *unknown*, which is tested with a process that loses its report, not with a real kill), a real network that is slow, and the wiring, which does not exist yet.

## Known limits

**Known limit, the door.** The kernel door that resolves a repository's name to its id, checks its visibility and records each push is not written. Until it is, the transport is deny-all and addresses are repository ids.

**Known limit, ledger.** A push that is accepted is not recorded in the ledger in this branch. The notice (`Notifier`) is not wired, because the module has no seam for writing an entry from a request that is not an API call; that is a decision for the owner. No push reaches the notice in this branch, because every push is refused without a credential, so nothing accepted goes unrecorded.

**Known limit, refs in the database.** A push moves the refs on disk, and nothing in the database records them: the server commits no ref row, and the module's records do not name the refs of a repository after a push.

**Known limit, visibility.** Nothing writes the visibility projection yet. Until the module writes it, no repository is public to the transport, so anonymous clone is refused everywhere.

**Known limit, force push.** The default branch's non-fast-forward refusal also refuses every other non-fast-forward update in the same push (see [Running Git](#running-git)).

The transport does not yet make a push durable before it is acknowledged, judge a push's objects, serve SSH, serve the `Archiver` services, spread work over several Git servers or keep a repository's data in object storage; each is on [Git hosting](index.md#push-path) or [Git access](access.md#clone-protocols). A repository's directory is not repacked, and loose objects pile up until housekeeping exists. Inspection refuses a repository above the documented 1,048,576-entry walk bound. A push needs disk for each push in flight, with the staging quota or reservation described above. The tests prove the checks against Git 2.56; the next Git release is adopted only after its release notes, configuration keys and hook events are compared with the last and the safety tests pass on it. The list of hook events is checked by a test, and a configuration key a release adds is refused by the server's own configuration until someone has reviewed it. The `Runner` the platform will use is not written. TLS, the resolution of names to ids and the trust in a forwarding proxy are the wiring's.
