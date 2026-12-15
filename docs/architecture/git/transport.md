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
Only the transport core is built, in `modules/git/role`: repository storage on disk, the smart HTTP handler, the callbacks it asks before and tells after, and the safe way it runs Git. It is not served by the running server: nothing starts it, no Git server registers with the main server, no repository record names a directory on disk, and no Git program is run by any command of the platform yet. SSH, the identity and protocol of a role server, the commit of refs in the database, rules on a push, large files, mirrors and archives are not built. A name in a code span that is not in `modules/git/role` is a planned spelling.
:::

**Up:** [Git hosting](index.md#git-servers) · [Server roles and placement](../index.md)  
**Down:** [Git access and integration](access.md)

## Problem and scope

A Git server holds repository data and serves clone and push. It may run inside the server process, on its own host, or on the customer's side, so it cannot read the main server's database or trust the address it is called by. It decides nothing about who may do what: the main server holds records and permissions. The transport core is the part that stays the same in every placement: where a repository lives on disk, how a request is checked and bounded before Git sees it, how Git is run, and what is reported afterward.

In scope: storage of repositories under a directory, the smart HTTP protocol (the list of refs, fetch and push, protocol version 2), limits, the question put to the caller before any repository is read, the notice after a push, and running Git. Out of scope: how the caller answers the question (the credentials and permissions of [Git access](access.md)), the rules a push is judged by and the commit of its refs ([Git hosting](index.md#push-path)), SSH, and the role's connection to the main server.

| Who | What they get |
|---|---|
| A person with Git | `git clone`, `git fetch` and `git push` over HTTPS, with protocol version 2 by default, partial and shallow clones, and a refusal that says what is wrong and what to do. |
| The main server (or the code in front of this one) | Two questions it answers (may this caller do this to this repository; a note after each push) and one it asks (does this repository exist here), with no permission system on the Git server's side. |
| An operator | Every limit as a setting, every request counted by how it ended, and Git run from a fixed environment whatever the repository holds. |

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| GSV-1 | A repository is stored by the id of its Organization and its own id, never by name, in a path made only of two UUIDs in one canonical form and fixed names, so a rename moves nothing and no text a person wrote is part of a path. A repository is made whole or not at all, and is gone from its address when `Delete` returns. | `Storage.path`, `Storage.Create`, `Storage.Delete` | `TestARepositoryIsKeptUnderTheIdsOfItsOrganizationAndItselfAndNeverItsName`, `TestCreateExistsAndDeleteAnswerForEachRepositoryAlone`, `TestAnIdThatIsNotAUUIDOrIsZeroReachesNoDirectory` |
| GSV-2 | One Organization cannot reach another's repository through the address, even when the caller's authorizer allows everything: the same repository id in two Organizations is two repositories, and an address that names another place, in another form or with a parent segment, reaches nothing. | The address is parsed to two canonical UUIDs and the path is made from both | `TestOneOrganizationCannotReachAnothersRepositoryThroughThePath`, `TestTheSameRepositoryIdInTwoOrganizationsIsTwoRepositories`, `TestAddressesThatTryToLeaveTheirPlaceReachNothing` |
| GSV-3 | Git is not run, and no repository is opened, before the `Authorizer` has answered allow. An authorizer that fails or answers with anything but allow, deny or not found refuses the request without saying why. There is no setting that serves a request unasked. | `Server.serve`; `Config` has no field that skips the question | `TestAnAuthorizerThatFailsOrAnswersNothingRefusesWithoutSayingWhy`, `TestTheAuthorizerIsAskedWhatTheRequestDoesAndNotMoreThanOnce` |
| GSV-4 | A caller who has not signed in is given one answer, a request to sign in, for a private repository, a missing one and a push to a public one, and a signed-in caller who may not read a repository is given the answer for a missing one. A caller who can read and not write is told so. Nothing in the answer names the repository. | `Server.answerNotAllowed`, and the contract of `Verdict` | `TestAnAnonymousCallerIsAnsweredAlikeForAPrivateRepositoryAndAMissingOne`, `TestAnAnonymousWriteToAPublicRepositoryIsAskedToSignInLikeAnyOtherRefusal`, `TestASignedInCallerIsAnsweredAlikeForARepositoryTheyMayNotReadAndAMissingOne`, `TestAReaderWhoPushesIsToldTheyMayReadButNotWrite`, `TestCloningAMissingRepositoryIsRefusedExactlyAsADeniedOneIs` |
| GSV-5 | Git runs from an absolute path with an environment of a fixed list of names, none inherited, and with command-line settings that no configuration of the repository can override: no hook runs, nothing is run for a file-system monitor, a signature, a transport, a pack, an askpass or the refs of an alternate, objects are checked as they arrive, and nothing runs in the background after a push. A repository that borrows objects from another directory, or is a link, is not served. | `gitCommand`, `pinnedConfig`, `Storage.open` | `TestTheHooksAndConfigurationOfARepositoryNeverRunOrApply`, `TestGitIsGivenAFixedEnvironmentAndFixedSettingsAndNothingOfTheServersOwn`, `TestARepositoryThatBorrowsObjectsIsNotServed`, `TestARepositoryThatIsALinkIsNotServed` |
| GSV-6 | Everything a client controls is bounded before Git sees it: a body by the limit of its kind as declared, as sent and after it is inflated; the first packet of a body must be a packet; a push's list of refs is read into memory up to a limit; the protocol header passes on only a version number from a closed set; a credential in the address is refused; the dumb protocol is refused. | `Server.checkBody`, `capReader`, `readPushRequest`, `checkProtocol` | `TestADeclaredLengthOverTheLimitIsRefusedBeforeAnythingIsRead`, `TestAGzipBodyThatInflatesPastTheLimitIsRefused`, `TestACapReaderStopsABodyAtItsLimitHoweverItIsPacked`, `TestMalformedRequestsAreRefusedAndRunNoGit`, `TestAPushRequestThatIsNotCommandsOrTooLongIsRefused`, `TestTheProtocolHeaderPassesOnOnlyAVersionNumber` |
| GSV-7 | A refusal for size, time, load or rule says which limit, what it is and what to do, in words Git shows the person, and a push stopped for size changes nothing. | `refuseTransfer`, `streamWriter.inject`, the messages of `Server` | `TestAPushOverTheLimitIsRefusedInWordsThatNameTheLimitAndNothingChanges`, `TestTheGateRefusesAPushInWordsBeforeAnythingIsStored` |
| GSV-8 | A transfer that makes no progress for the idle time, or outlasts its total time, is ended, and the process Git was run as with it. The number of Git processes at once, and one caller's share of them, is limited: a request past either is refused with a hint to retry, a caller past their share at once. | `watchIdle`, the context of `Server.transfer`, `limiter` | `TestATransferThatMakesNoProgressIsEndedByTheIdleWatchAndNotBeforeAnyBytesMoveItsClockOn`, `TestATransferThatOutlastsItsTimeLimitIsEndedAndToldWhy`, `TestARequestPastTheServersShareIsRefusedWithAHintAndACallerPastItsShareAtOnce`, `TestTheLimiterHoldsTheServersShareAndTheCallers` |
| GSV-9 | After a push, the `Notifier` is given the refs Git reported as updated, each with its old id, its new id and its name, and nothing for a push that moved nothing or was refused. The report is read from the answer Git sends the client, not from a hook. | `report`, `readPushRequest`, `Server.transfer` | `TestPushCloneAndFetchWorkAgainstARealGit`, `TestAnEmptyPushAndAFailedPushAreNotReported`, `TestTheReportIsReadWithAndWithoutSidebandAndInAnyPieces` |
| GSV-10 | Every request is reported to the `Observer` with its transport, service, outcome, status, duration and bytes, whatever way it ended, a refusal before any Git ran included. | `Server.ServeHTTP` | `TestEveryRequestIsObservedWhateverWayItEnds` |
| GSV-11 | Protocol version 2 is spoken whenever the client asks for it, and version 0 still works; a partial clone and a shallow clone are served. | `Server.transfer` passes the checked version on; `pinnedConfig` allows filters | `TestProtocolVersionTwoIsUsedByDefaultAndVersionZeroStillWorks`, `TestPartialAndShallowClonesAreServed`, `TestARefAdvertisementIsAnnouncedAsTheProtocolDemandsAndCannotBeCached` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Storage | `modules/git/role/storage.go` | Make, delete and check repositories under one directory. |
| Server | `modules/git/role/server.go`, `stream.go`, `limiter.go` | The smart HTTP handler, its limits and its answers. |
| Callbacks | `modules/git/role/access.go` | `Authorizer`, `Notifier`, `Gate` and `Observer`, and the types they pass. |
| Running Git | `modules/git/role/gitcmd.go`, `runner.go` | The fixed environment and settings, and the `Runner` the server's wiring supplies. |
| Protocol reading | `modules/git/role/pktline.go` | The list of refs a push names and the status Git reports. |

```mermaid
%% alt: A request is parsed, checked, put to the authorizer, bounded, run through Git, and reported to the notifier and observer.
flowchart LR
  R["request"]
  P["parse address and headers"]
  A["Authorizer: allow, deny, not found"]
  O["open repository"]
  L["take a slot"]
  G["Gate (push only)"]
  X["run Git through the Runner"]
  N["Notifier, Observer"]
  R --> P --> A --> O --> L --> G --> X --> N
```

*Figure: nothing reads a repository before the authorizer allows the request, and Git is started only after the request's size, framing and the caller's share of the server have been checked.*

## Mechanism

### Layout

A repository is kept at `<root>/repositories/<organization id>/<xx>/<repository id>.git`, where `xx` is the last two characters of the repository id (the random end of a version 7 identifier), which spreads one Organization's repositories over up to 256 directories. Beside it are `.tmp`, where a repository is made before it is moved into place, `.removed`, where a deleted one waits to be erased, and `.home`, the empty directory Git is given as its home. A repository is made with `git init --bare`, no template and the default branch given, so a new repository holds no sample hook and its HEAD names the branch the record says.

### Address

```
/{organization id}/{repository id}.git/info/refs?service=git-upload-pack
/{organization id}/{repository id}.git/info/refs?service=git-receive-pack
/{organization id}/{repository id}.git/git-upload-pack
/{organization id}/{repository id}.git/git-receive-pack
```

Both ids are lower-case UUIDs. The address a person types names the Organization and the repository by name; whatever resolves those names, and an old name, to ids mounts the server behind them, so a rename changes nothing here.

### Request

1. **Parse.** The address, the method and the query. The dumb protocol is refused, and so is a credential in the address. The `Git-Protocol` header is checked and only a version number from 0 to 2 is passed on. A transfer's content type, encoding and declared length are checked.
2. **Ask.** The `Authorizer` is given the Organization, the repository id, the operation (read for fetch and its list of refs, write for push and its list of refs), the headers that carry the credential and whether the request was secure. It answers allow, deny or not found, and names the caller (empty for no one signed in). Deny and not found are answered with the same text to a caller who is not signed in (401 and a request to sign in), and not found with a 404 to one who is. An authorizer answers not found, not deny, for a caller who may not read the repository.
3. **Open.** The repository must be a real directory with a HEAD, an objects directory and no alternates.
4. **Take a slot.** At most `MaxConcurrent` Git processes run at once and at most `MaxPerCaller` of them for one caller; a request waits up to `QueueWait` for a slot.
5. **Read.** The body is limited as sent and after inflating. A fetch's first bytes must be a packet. A push's list of refs, up to the first flush packet, is read into memory (at most `MaxCommandBytes`) and must ask for the status of each ref; the `Gate` is given these refs and may refuse.
6. **Run.** `git upload-pack` or `git receive-pack` in its stateless form, with the pack streamed in and Git's answer streamed out as it is written, under the timeouts below.
7. **Tell.** For a push, the status Git sent the client is read as it passes, and the refs reported as updated are given to the `Notifier`. The `Observer` is told how the request ended.

### Running Git

The `Runner` is the one thing the server does not supply itself. A module may import only the kernel's surface for modules, which has no process package, and no code but the kernel's may start a process, so the Git server is given a `Runner` by its wiring. The contract a `Runner` keeps is on the type: run the program as given with exactly the environment given, in a process group of its own; kill the whole group when the context ends and not return before it has exited; return an error for a failure to start or a status other than zero. The time limits are the server's: it ends a transfer by cancelling the context.

Git's environment is `PATH` (the directory of the binary), `HOME` and `XDG_CONFIG_HOME` (an empty directory), `TMPDIR`, `TZ`, `LC_ALL`, no system or user configuration, no prompt, `GIT_ASKPASS` set to a program that refuses, `GIT_PAGER`, no optional locks, no replace objects, and the checked protocol version. Nothing is inherited, so a variable of the server's shell that would change what Git runs (an external diff, a proxy command, a trace file, a template or exec path, a pager or editor) never reaches it. The settings on its command line are the ones a repository's configuration could otherwise use to run a program or relax a check: hooks, file-system monitor, signature programs, transport and credential helpers, the command that lists the refs of an alternate, automatic collection and maintenance, and the checks on the objects of a push; they beat every file, so the repository's own configuration never applies to them.

### Reporting a push

A push is read as it passes, with no hook: the list of refs at the start of the request gives each ref's old and new id, and the status Git writes at the end (`unpack ok`, then `ok <ref>` or `ng <ref> <reason>` for each ref) tells which were updated. The notice carries only the refs that were. A hook point exists before Git runs: the `Gate` sees the names and ids of the refs a push asks to move, so it can judge a namespace or a deletion, not an object. Rules that need the objects (a non-fast-forward update, the contents of a commit, the size of a file) need a check inside Git's receive, which sees the pushed objects while they are held apart; that, and the commit of refs in one database transaction before the push is acknowledged, are the planned parts of the [push path](index.md#push-path). Until then the notice is given after Git has finished and the client has been told.

## Data model

The Git server holds no table. Its state is the directory above, and the records that say which repository is where are the main server's (`git.repositories.git_server_id`).

## Failure modes

| Situation | What happens | Test |
|---|---|---|
| The authorizer fails | 503 with no detail; no Git is run | `TestAnAuthorizerThatFailsOrAnswersNothingRefusesWithoutSayingWhy` |
| The repository is allowed and not on this server | 404, as for any missing repository | `TestOneOrganizationCannotReachAnothersRepositoryThroughThePath` |
| A push is over its size | The pusher reads the limit and what to do; nothing is changed | `TestAPushOverTheLimitIsRefusedInWordsThatNameTheLimitAndNothingChanges` |
| The server is at its limit of Git processes | 503 and a retry hint after `QueueWait`; for a caller at their share, 429 at once | `TestARequestPastTheServersShareIsRefusedWithAHintAndACallerPastItsShareAtOnce` |
| A transfer stalls or outlasts its time | The process group is killed; the client is told, by 504 before any output and by an ended connection after | `TestATransferThatOutlastsItsTimeLimitIsEndedAndToldWhy` |
| A request is not the protocol | Refused before Git runs | `TestMalformedRequestsAreRefusedAndRunNoGit` |
| The notifier fails | Logged; the push stands | not tested |
| The client leaves during a push | Git is killed with the request; refs it had not yet updated stay as they were, and the notice covers what Git had reported | not tested |

## Limits

Every limit is a field of `Limits`, a setting of the server that makes the handler. A zero value takes the default, and a negative one is refused.

| Limit | Default |
|---|---|
| List of refs (advertisement) | 60 seconds |
| A transfer with no progress | 5 minutes |
| A transfer, in all | 6 hours |
| A push request, as sent and inflated | 2 GiB |
| A fetch request, as sent and inflated | 32 MiB |
| The refs a push names, read before Git runs | 8 MiB |
| Git processes at once, and one caller's share | 32 and 16 |
| Wait for a slot | 30 seconds |
| Standard error kept from a Git process | 64 KiB |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| The package is under `modules/git` and is given a `Runner`. | A package in the kernel that starts Git itself. | The kernel has no Git, and the rules keep process starting in one reviewed place. | The wiring of the Git server must supply a `Runner` before anything runs. |
| The notice is read from Git's own answer. | A hook program in each repository. | No program of the repository runs, and no second binary is needed on the Git server. | The notice is after the fact: it cannot hold the acknowledgement of a push. |
| A refusal of a transfer is a successful answer that carries Git's error. | A 4xx status. | Git prints the body of a successful answer and only the status of a failed one. | A tool that is not Git must look at the content type. |
| An authorizer is asked once, in the request, with the credential's headers. | Credentials checked by this package. | The Git server has no permission system and may run apart from the one that has. | Every request waits for the authorizer's answer. |

## Verification

The tests run the real `git` binary against a test HTTP server: a push, a clone, a fetch, a protocol version 2 clone, a partial and a shallow clone, a refused push, a clone of a missing repository, an oversize push, malformed requests, a repository with hooks and configuration that name programs to run (the test fails if any runs), and two Organizations. The parts that cannot be run with a real client (the idle watch, a hung Git) are run with a fake clock and a fake process. What is not tested: a Git process killed by a limit while it is writing refs, the behavior of a real network that is slow, and any `Runner` but the one the tests use.

## Known limits

The transport does not yet make a push durable before it is acknowledged, judge a push's objects, serve SSH, serve the `Archiver` services, spread work over several Git servers or keep a repository's data in object storage; each is on [Git hosting](index.md#push-path) or [Git access](access.md#clone-protocols). A repository's directory is not repacked, and loose objects pile up until housekeeping exists. The `Runner` the platform will use is not written.
