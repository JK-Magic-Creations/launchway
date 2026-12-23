---
title: "Command-line reference"
level: reference
status: exists
question: "Which commands, flags and exit codes does the launchway command line have?"
---

# Command-line reference

**Question.** Which commands, flags and exit codes does the `launchway` command line have?

**Up:** [Reference](index.md) · [Using the command line](../guide/command-line.md)

The `launchway` program makes one command of each operation a bearer token can reach, at run time, from the contract the server serves; the tables below are written from the committed contract `api/openapi.yaml` by `kernel/api/faces`, and a test (`TestTheCLIReferenceIsWrittenFromTheContract`) fails when they are out of date. A server of another version has the commands of its own contract, so `launchway <area> <command> --help` is the reference for that server.

## Flags of every command

| Flag | Meaning | Source |
|---|---|---|
| `--org SLUG` | The Organization for `{organization}`; the profile's when left out. | `kernel/api/faces/cli/run.go` |
| `--profile NAME` | The profile to use; the current one when left out. | `kernel/api/faces/cli/run.go` |
| `--token-file FILE` | A file that holds a token, used with `--server`: a plain file of mode 0600 that you own, or a link to a file of yours or root's that others cannot write (a Kubernetes Secret volume; mount it with `defaultMode: 0400`). | `kernel/api/faces/cli/creds.go` |
| `--server URL` | The server's address; only with `--token-file` or `auth login`. | `kernel/api/faces/cli/command.go` |
| `--output`, `-o` | `table`, `json` or `yaml`; a table on a terminal, JSON otherwise. | `kernel/api/faces/cli/command.go` |
| `--columns a,b` | The columns of a table, by property name. | `kernel/api/faces/output.go` |
| `--body FILE` | The request body as JSON from a file, or `-` for standard input; flags are laid over it. | `kernel/api/faces/request.go` |
| `--debug` | Prints each request and answer with the credential replaced. | `kernel/api/faces/cli/conn.go` |
| `--allow-http` | Allows plain http to a machine that is not this one. | `kernel/api/faces/cli/server.go` |

## Commands of the program

| Command | What it does | Source |
|---|---|---|
| `auth login --server URL --org SLUG --token-stdin` | Reads a token from standard input, checks it with the server and keeps it as a profile. | `kernel/api/faces/cli/auth.go` |
| `auth status` | Lists the profiles and marks the current one; prints no token. | `kernel/api/faces/cli/auth.go` |
| `auth switch NAME` | Makes a profile the current one. | `kernel/api/faces/cli/auth.go` |
| `auth logout` | Forgets the current profile, or the one `--profile` names. | `kernel/api/faces/cli/auth.go` |
| `git import <source-url> <name>` | Brings a repository from another host to the Organization, from this machine with your Git (Linux only for now); see [Git hosting](../guide/git-hosting.md). | `kernel/api/faces/cli/gitimport/import.go` |
| `delegate --token-id ID` | Prints the address where a person confirms, with a passkey, that one token may decide in their name. It makes nothing itself. Takes `--everything` or `--area secrets\|stations`, `--network ADDRESS/LENGTH` or `--anywhere`, `--secret STORE:KEY` for each secret (needed with `--everything` or the secrets area), and optionally `--days N` (30, 90 at most) and `--irreversible`. | `kernel/api/faces/cli/delegate.go` |
| `version` | Prints the build's version. | `kernel/api/faces/cli/run.go` |

## Exit codes

| Code | Meaning | Source |
|---|---|---|
| 0 | The command succeeded. | `kernel/api/faces/cli/report.go` |
| 1 | The server refused the request (a 4xx answer other than not found). | `kernel/api/faces/cli/command.go` |
| 2 | The command line does not fit the command, or the credentials file is not private. | `kernel/api/faces/cli/report.go` |
| 3 | The server or the network failed, or the contract could not be used. | `kernel/api/faces/cli/command.go` |
| 4 | The thing asked for was not found (404). | `kernel/api/faces/cli/command.go` |

## Commands made from the contract

<!-- reference:begin -->

### access

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `access create-role-server` | `createRoleServer` | Register a role server | `roles.manage` |
| `access create-service-account` | `createServiceAccount` | Make a service account or an agent | `service_accounts.manage` |
| `access create-station-pool` | `createStationPool` | Make a pool of Stations | `stations.manage` |
| `access disable-service-account <account>` | `disableServiceAccount` | Disable a service account | `service_accounts.manage` |
| `access end-all-delegations` | `endAllDelegations` | End every delegation you made | `tokens.manage` |
| `access end-delegation <delegation>` | `endDelegation` | End a delegation | `tokens.manage` |
| `access get-role-replica <replica>` | `getRoleReplica` | Read a replica | `roles.read` |
| `access get-role-server <server>` | `getRoleServer` | Read a role server | `roles.read` |
| `access list-delegations` | `listDelegations` | List delegations | `tokens.manage` |
| `access list-deploy-keys` | `listDeployKeys` | List the deploy keys of the Organization | `deploy_keys.manage` |
| `access list-former-members` | `listFormerMembers` | List the members who left an Organization | `member.manage` |
| `access list-identity-connections` | `listIdentityConnections` | List the providers the Organization connected | `identity_connections.read` |
| `access list-invitations` | `listInvitations` | List the invitations of an Organization | `member.manage` |
| `access list-made-by-member <member>` | `listMadeByMember` | List what a member made for an Organization | `member.manage` |
| `access list-members` | `listMembers` | List the members of an Organization | `member.read` |
| `access list-my-tokens` | `listMyTokens` | List the caller's API tokens | `tokens.manage` |
| `access list-role-replicas <server>` | `listRoleReplicas` | List the replicas of a role server | `roles.read` |
| `access list-role-servers` | `listRoleServers` | List the role servers | `roles.read` |
| `access list-service-account-tokens <account>` | `listServiceAccountTokens` | List the API tokens of a service account | `service_accounts.read` |
| `access list-service-accounts` | `listServiceAccounts` | List the service accounts of an Organization | `service_accounts.read` |
| `access list-station-pools` | `listStationPools` | List the pools of Stations of an Organization | `stations.read` |
| `access list-stations <pool>` | `listStations` | List the Stations of a pool | `stations.read` |
| `access reject-pending-role-replicas <server>` | `rejectPendingRoleReplicas` | Refuse every pending replica of a role server | `roles.manage` |
| `access reject-role-replica <replica>` | `rejectRoleReplica` | Refuse a pending replica | `roles.manage` |
| `access remove-deploy-key <key>` | `removeDeployKey` | Remove a deploy key of the Organization | `deploy_keys.manage` |
| `access revoke-my-token <token>` | `revokeMyToken` | Revoke one of the caller's API tokens | `tokens.manage` |
| `access revoke-role-replica <replica>` | `revokeRoleReplica` | Revoke a replica | `roles.manage` |
| `access revoke-service-account-token <account> <token>` | `revokeServiceAccountToken` | Revoke a token of a service account | `service_accounts.manage` |
| `access revoke-station <station>` | `revokeStation` | Revoke a Station | `stations.manage` |
| `access void-role-join-code <code>` | `voidRoleJoinCode` | Void a join code | `roles.manage` |

### audit

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `audit get-audit-trail-entry <entry>` | `getAuditTrailEntry` | Read one entry of the audit trail of an Organization | `audit.read` |
| `audit list-audit-kinds` | `listAuditKinds` | List the kinds of entry of the audit trail | `audit.read` |
| `audit list-audit-trail` | `listAuditTrail` | Search the audit trail of an Organization | `audit.read` |

### delivery

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `delivery archive-environment <environment>` | `deliveryArchiveEnvironment` | Archive an environment | `delivery.admin` |
| `delivery check-environment <environment>` | `deliveryCheckEnvironment` | Check whether a launch to an environment may go | `delivery.read` |
| `delivery create-environment` | `deliveryCreateEnvironment` | Make an environment | `delivery.create` |
| `delivery create-freeze` | `deliveryCreateFreeze` | Set a freeze | `delivery.admin` |
| `delivery create-tier` | `deliveryCreateTier` | Define a tier | `delivery.admin` |
| `delivery delete-environment <environment>` | `deliveryDeleteEnvironment` | Remove an archived environment for good | `delivery.protect` |
| `delivery delete-tier <tier>` | `deliveryDeleteTier` | Remove a tier | `delivery.protect` |
| `delivery ensure-environment` | `deliveryEnsureEnvironment` | Find an environment, or make it if the caller may | `delivery.create` |
| `delivery get-defaults` | `deliveryGetDefaults` | Read what the Organization sets for all its environments | `delivery.read` |
| `delivery get-environment <environment>` | `deliveryGetEnvironment` | Read an environment | `delivery.read` |
| `delivery lift-freeze <freeze>` | `deliveryLiftFreeze` | Lift a freeze | `delivery.protect` |
| `delivery list-environments` | `deliveryListEnvironments` | List the environments of an Organization | `delivery.read` |
| `delivery list-freezes` | `deliveryListFreezes` | List the freezes of an Organization | `delivery.read` |
| `delivery list-tiers` | `deliveryListTiers` | List the tiers of an Organization | `delivery.read` |
| `delivery order-environments` | `deliveryOrderEnvironments` | Set the promotion order of the environments | `delivery.admin` |
| `delivery protect-environment <environment>` | `deliveryProtectEnvironment` | Change the protection of an environment | `delivery.protect` |
| `delivery set-defaults` | `deliverySetDefaults` | Set what the Organization sets for all its environments | `delivery.protect` |
| `delivery set-environment-tier <environment>` | `deliverySetEnvironmentTier` | Set or confirm the tier of an environment | `delivery.admin` |
| `delivery unarchive-environment <environment>` | `deliveryUnarchiveEnvironment` | Take out of the archive an environment | `delivery.admin` |
| `delivery update-environment <environment>` | `deliveryUpdateEnvironment` | Change the description of an environment | `delivery.admin` |
| `delivery update-tier <tier>` | `deliveryUpdateTier` | Change a tier | `delivery.protect` |

### devices

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `devices create-assignment` | `devicesCreateAssignment` | Assign a version of a profile to a target | `devices.manage` |
| `devices create-device` | `devicesCreateDevice` | Make a device | `devices.manage` |
| `devices create-profile` | `devicesCreateProfile` | Make a configuration profile | `devices.manage` |
| `devices create-profile-version <profile>` | `devicesCreateProfileVersion` | Make a version of a profile | `devices.manage` |
| `devices create-target` | `devicesCreateTarget` | Make a target | `devices.manage` |
| `devices get-assignment <assignment>` | `devicesGetAssignment` | Read an assignment | `devices.read` |
| `devices get-device <device>` | `devicesGetDevice` | Read a device | `devices.read` |
| `devices get-profile <profile>` | `devicesGetProfile` | Read a configuration profile | `devices.read` |
| `devices get-profile-version <profile> <number>` | `devicesGetProfileVersion` | Read a version of a profile | `devices.read` |
| `devices get-target <target>` | `devicesGetTarget` | Read a target | `devices.read` |
| `devices list-assignments` | `devicesListAssignments` | List the assignments | `devices.read` |
| `devices list-devices` | `devicesListDevices` | List the devices | `devices.read` |
| `devices list-facts <device>` | `devicesListFacts` | List the facts of a device | `devices.read` |
| `devices list-history <device>` | `devicesListHistory` | List the history of a device | `devices.read` |
| `devices list-profile-versions <profile>` | `devicesListProfileVersions` | List the versions of a profile | `devices.read` |
| `devices list-profiles` | `devicesListProfiles` | List the configuration profiles | `devices.read` |
| `devices list-targets` | `devicesListTargets` | List the targets | `devices.read` |
| `devices report-facts <device>` | `devicesReportFacts` | Report facts about a device | `devices.manage` |
| `devices retire-assignment <assignment>` | `devicesRetireAssignment` | End an assignment | `devices.manage` |
| `devices retire-device <device>` | `devicesRetireDevice` | Retire a device | `devices.manage` |
| `devices retire-profile <profile>` | `devicesRetireProfile` | Retire a configuration profile | `devices.manage` |
| `devices retire-profile-version <profile> <number>` | `devicesRetireProfileVersion` | Retire a version of a profile | `devices.manage` |
| `devices retire-target <target>` | `devicesRetireTarget` | Retire a target | `devices.manage` |
| `devices update-assignment <assignment>` | `devicesUpdateAssignment` | Move an assignment to another version | `devices.manage` |
| `devices update-device <device>` | `devicesUpdateDevice` | Change a device | `devices.manage` |
| `devices update-profile <profile>` | `devicesUpdateProfile` | Change a configuration profile | `devices.manage` |
| `devices update-target <target>` | `devicesUpdateTarget` | Change a target | `devices.manage` |

### git

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `git apply-pull-suggestions <repository> <number>` | `gitApplyPullSuggestions` | Apply suggestions to a pull request | `git.push` |
| `git ask-pull-reviewer <repository> <number> <reviewer>` | `gitAskPullReviewer` | Ask a member for a review | `git.pull_write` |
| `git close-pull-request <repository> <number>` | `gitClosePullRequest` | Close a pull request | `git.pull_write` |
| `git commit-files <repository>` | `gitCommitFiles` | Commit files to a branch | `git.push` |
| `git compare <repository>` | `gitCompare` | Compare two refs | `git.read` |
| `git compare-pull-revisions <repository> <number>` | `gitComparePullRevisions` | Compare two revisions of a pull request | `git.read` |
| `git create-branch <repository>` | `gitCreateBranch` | Make a branch | `git.push` |
| `git create-repository` | `gitCreateRepository` | Make a repository | `git.create` |
| `git create-tag <repository>` | `gitCreateTag` | Make a tag | `git.push` |
| `git delete-branch <repository>` | `gitDeleteBranch` | Delete a branch | `git.push` |
| `git delete-mirror <repository> <mirror>` | `gitDeleteMirror` | Remove a push mirror | `git.admin` |
| `git delete-pull-comment <repository> <number> <thread> <comment>` | `gitDeletePullComment` | Delete a comment | `git.review` |
| `git delete-repository <repository>` | `gitDeleteRepository` | Move a repository to the trash | `git.admin` |
| `git delete-tag <repository>` | `gitDeleteTag` | Delete a tag | `git.push` |
| `git dismiss-pull-review <repository> <number> <review>` | `gitDismissPullReview` | Dismiss a review | `git.review` |
| `git download-archive <repository>` | `gitDownloadArchive` | Download the files of a ref as one archive | `git.read` |
| `git edit-pull-comment <repository> <number> <thread> <comment>` | `gitEditPullComment` | Change a comment | `git.review` |
| `git get-blame <repository>` | `gitGetBlame` | Blame a file | `git.read` |
| `git get-blob <repository>` | `gitGetBlob` | Read a file of a repository | `git.read` |
| `git get-commit <repository> <commit>` | `gitGetCommit` | Read a commit | `git.read` |
| `git get-mirror <repository> <mirror>` | `gitGetMirror` | Read a push mirror | `git.admin` |
| `git get-org-ref-rule <rule>` | `gitGetOrgRefRule` | Read a rule of refs of the Organization | `git.admin` |
| `git get-pull-diff <repository> <number>` | `gitGetPullDiff` | Read the patch of one file of a pull request | `git.read` |
| `git get-pull-files <repository> <number>` | `gitGetPullFiles` | List what a pull request changes | `git.read` |
| `git get-pull-mergeability <repository> <number>` | `gitGetPullMergeability` | Ask whether a pull request can be merged | `git.read` |
| `git get-pull-request <repository> <number>` | `gitGetPullRequest` | Read a pull request | `git.read` |
| `git get-pull-review-standing <repository> <number>` | `gitGetPullReviewStanding` | See what the reviewers say now | `git.read` |
| `git get-raw-file <repository>` | `gitGetRawFile` | Download a file of a repository | `git.read` |
| `git get-ref-protection <repository>` | `gitGetRefProtection` | Say what applies to a ref | `git.admin` |
| `git get-ref-rule <repository> <rule>` | `gitGetRefRule` | Read a rule of refs of a repository | `git.admin` |
| `git get-repository <repository>` | `gitGetRepository` | Read a repository | `git.read` |
| `git list-commits <repository>` | `gitListCommits` | List the commits of a ref | `git.read` |
| `git list-mirrors <repository>` | `gitListMirrors` | List the push mirrors of a repository | `git.admin` |
| `git list-org-ref-rules` | `gitListOrgRefRules` | List the rules of refs of the Organization | `git.admin` |
| `git list-pull-checks <repository> <number>` | `gitListPullChecks` | List the checks of a pull request | `git.read` |
| `git list-pull-requests <repository>` | `gitListPullRequests` | List pull requests | `git.read` |
| `git list-pull-reviews <repository> <number>` | `gitListPullReviews` | List the reviews of a pull request | `git.read` |
| `git list-pull-revisions <repository> <number>` | `gitListPullRevisions` | List the revisions of a pull request | `git.read` |
| `git list-pull-threads <repository> <number>` | `gitListPullThreads` | List the comments on a pull request | `git.read` |
| `git list-ref-rules <repository>` | `gitListRefRules` | List the rules of refs of a repository | `git.admin` |
| `git list-refs <repository>` | `gitListRefs` | List the branches or tags of a repository | `git.read` |
| `git list-repositories` | `gitListRepositories` | List the repositories of an Organization | `git.read` |
| `git list-servers` | `gitListServers` | List the Git servers | `git.read` |
| `git list-trash` | `gitListTrash` | List the trash of repositories | `git.admin` |
| `git list-tree <repository>` | `gitListTree` | List a directory of a repository | `git.read` |
| `git mark-pull-file-viewed <repository> <number>` | `gitMarkPullFileViewed` | Mark a file of a pull request as viewed | `git.read` |
| `git merge-pull-request <repository> <number>` | `gitMergePullRequest` | Merge a pull request | `git.merge` |
| `git open-pull-request <repository>` | `gitOpenPullRequest` | Open a pull request | `git.pull_write` |
| `git prepare-repository <repository>` | `gitPrepareRepository` | Make a repository that was not made | `git.create` |
| `git reconcile-disk` | `gitReconcileDisk` | Compare the repositories with the disk | `git.admin` |
| `git register-server` | `gitRegisterServer` | Register a Git server | `git.servers` |
| `git release-old-name <repository>` | `gitReleaseOldName` | Release an old name of a repository | `git.admin` |
| `git rename-branch <repository>` | `gitRenameBranch` | Rename a branch | `git.push` |
| `git reopen-pull-request <repository> <number>` | `gitReopenPullRequest` | Reopen a pull request | `git.pull_write` |
| `git reply-pull-thread <repository> <number> <thread>` | `gitReplyPullThread` | Reply in a thread of comments | `git.review` |
| `git resolve-pull-thread <repository> <number> <thread>` | `gitResolvePullThread` | Resolve a thread of comments | `git.review` |
| `git restore-repository <repository-id>` | `gitRestoreRepository` | Restore a repository from the trash | `git.admin` |
| `git review-pull-request <repository> <number>` | `gitReviewPullRequest` | Review a pull request | `git.review` |
| `git set-repository-visibility <repository>` | `gitSetRepositoryVisibility` | Set who may read a repository | `git.visibility` |
| `git start-pull-thread <repository> <number>` | `gitStartPullThread` | Comment on a pull request | `git.review` |
| `git sync-mirror <repository> <mirror>` | `gitSyncMirror` | Push a mirror now | `git.admin` |
| `git test-pull-request <repository> <number>` | `gitTestPullRequest` | Test a pull request again | `git.pull_write` |
| `git unask-pull-reviewer <repository> <number> <reviewer>` | `gitUnaskPullReviewer` | Take back the asking of a review | `git.pull_unask` |
| `git update-mirror <repository> <mirror>` | `gitUpdateMirror` | Change a push mirror | `git.admin` |
| `git update-pull-request <repository> <number>` | `gitUpdatePullRequest` | Change a pull request | `git.pull_write` |
| `git update-repository <repository>` | `gitUpdateRepository` | Change a repository | `git.admin` |
| `git upload-file <repository>` | `gitUploadFile` | Upload a file to a branch | `git.push` |

### inventory

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `inventory archive-product <product>` | `inventoryArchiveProduct` | Archive a Product | `inventory.manage` |
| `inventory clear-product-owner <product>` | `inventoryClearProductOwner` | Clear the owner of a Product | `inventory.configure` |
| `inventory clear-project-owner <project>` | `inventoryClearProjectOwner` | Clear the owner of a Project | `inventory.configure` |
| `inventory create-product` | `inventoryCreateProduct` | Make a Product | `inventory.manage` |
| `inventory define-field-definition` | `inventoryDefineFieldDefinition` | Define a custom field | `inventory.configure` |
| `inventory define-identifier-scheme` | `inventoryDefineIdentifierScheme` | Define an identifier scheme | `inventory.configure` |
| `inventory get-level-names` | `inventoryGetLevelNames` | Read the names of the levels | `inventory.read` |
| `inventory get-product <product>` | `inventoryGetProduct` | Read a Product | `inventory.read` |
| `inventory get-project <project>` | `inventoryGetProject` | Read the facts of a Project | `inventory.read` |
| `inventory list-field-definitions` | `inventoryListFieldDefinitions` | List the custom fields | `inventory.read` |
| `inventory list-identifier-schemes` | `inventoryListIdentifierSchemes` | List the identifier schemes | `inventory.read` |
| `inventory list-products` | `inventoryListProducts` | List the Products of an Organization | `inventory.read` |
| `inventory list-projects` | `inventoryListProjects` | List the Projects of an Organization | `inventory.read` |
| `inventory retire-field-definition <level> <key>` | `inventoryRetireFieldDefinition` | Retire a custom field | `inventory.configure` |
| `inventory retire-identifier-scheme <scheme>` | `inventoryRetireIdentifierScheme` | Retire an identifier scheme | `inventory.configure` |
| `inventory set-level-names` | `inventorySetLevelNames` | Name the levels | `inventory.configure` |
| `inventory star-project <project>` | `inventoryStarProject` | Star a Project | `inventory.read` |
| `inventory take-product-ownership <product>` | `inventoryTakeProductOwnership` | Take the ownership of a Product | `inventory.configure` |
| `inventory take-project-ownership <project>` | `inventoryTakeProjectOwnership` | Take the ownership of a Project | `inventory.configure` |
| `inventory unarchive-product <product>` | `inventoryUnarchiveProduct` | Take a Product out of the archive a Product | `inventory.manage` |
| `inventory unstar-project <project>` | `inventoryUnstarProject` | Take the star off a Project | `inventory.read` |
| `inventory update-product <product>` | `inventoryUpdateProduct` | Change a Product | `inventory.manage` |
| `inventory update-project <project>` | `inventoryUpdateProject` | Change the facts of a Project | `inventory.manage` |

### ping

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `ping cancel-station-echo <item>` | `pingCancelStationEcho` | Cancel a queued Station echo | `ping.write` |
| `ping echo` | `echo` | Repeat a message back | `ping.write` |
| `ping queue-station-echo` | `pingQueueStationEcho` | Queue an echo for a pool's Stations | `ping.write` |
| `ping whoami` | `whoami` | Say who the caller is in an Organization | `ping.read` |

### pipelines

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `pipelines archive-pipeline <pipeline>` | `pipelinesArchivePipeline` | Archive a pipeline | `pipelines.admin` |
| `pipelines ask-file-read <pipeline>` | `pipelinesAskFileRead` | Have a Station read the file of a pipeline now | `pipelines.run` |
| `pipelines cancel-flight <flight>` | `pipelinesCancelFlight` | Cancel a Flight | `pipelines.run` |
| `pipelines create-pipeline` | `pipelinesCreatePipeline` | Make a pipeline | `pipelines.create` |
| `pipelines download-artifact <flight> <artifact>` | `pipelinesDownloadArtifact` | Download an artifact | `pipelines.read` |
| `pipelines download-tests <flight> <report>` | `pipelinesDownloadTests` | Download the list of the tests of a step | `pipelines.read` |
| `pipelines get-file-read <pipeline> <read>` | `pipelinesGetFileRead` | See whether a Station has read the file of a pipeline | `pipelines.read` |
| `pipelines get-flight <flight>` | `pipelinesGetFlight` | Read a Flight | `pipelines.read` |
| `pipelines get-flight-by-number <pipeline> <number>` | `pipelinesGetFlightByNumber` | Read a Flight of a pipeline by its number | `pipelines.read` |
| `pipelines get-pipeline <pipeline>` | `pipelinesGetPipeline` | Read a pipeline | `pipelines.read` |
| `pipelines get-pipeline-file <pipeline>` | `pipelinesGetPipelineFile` | Read the file of a pipeline as a Station read it | `pipelines.read` |
| `pipelines list-flight-artifacts <flight>` | `pipelinesListFlightArtifacts` | List the artifacts of a Flight | `pipelines.read` |
| `pipelines list-flight-splits <flight>` | `pipelinesListFlightSplits` | List the divided steps of a Flight | `pipelines.read` |
| `pipelines list-flight-steps <flight>` | `pipelinesListFlightSteps` | List the steps of a Flight | `pipelines.read` |
| `pipelines list-flight-test-failures <flight>` | `pipelinesListFlightTestFailures` | List the tests of a Flight that failed | `pipelines.read` |
| `pipelines list-flight-tests <flight>` | `pipelinesListFlightTests` | List the test reports of a Flight | `pipelines.read` |
| `pipelines list-flights <pipeline>` | `pipelinesListFlights` | List the Flights of a pipeline | `pipelines.read` |
| `pipelines list-pipelines` | `pipelinesListPipelines` | List the pipelines of an Organization | `pipelines.read` |
| `pipelines list-secret-grants` | `pipelinesListSecretGrants` | List the grants of secrets | `secrets.grant` |
| `pipelines list-split-items <flight> <step> <part>` | `pipelinesListSplitItems` | List what a part of a divided step had to do | `pipelines.read` |
| `pipelines list-test-failures <pipeline>` | `pipelinesListTestFailures` | List the tests of a pipeline that failed | `pipelines.read` |
| `pipelines list-trash` | `pipelinesListTrash` | List the trash of pipelines | `pipelines.admin` |
| `pipelines plan-rerun <flight>` | `pipelinesPlanRerun` | Say what running a Flight again would do | `pipelines.run` |
| `pipelines read-step-log <flight> <step>` | `pipelinesReadStepLog` | Read the log of a step | `pipelines.read` |
| `pipelines read-step-log-text <flight> <step>` | `pipelinesReadStepLogText` | Read a piece of the log of a step as text | `pipelines.read` |
| `pipelines rerun-flight <flight>` | `pipelinesRerunFlight` | Run a Flight again | `pipelines.run` |
| `pipelines restore-pipeline <pipeline-id>` | `pipelinesRestorePipeline` | Restore a pipeline from the trash | `pipelines.admin` |
| `pipelines revoke-secret-grant <grant-id>` | `pipelinesRevokeSecretGrant` | Take a grant of a secret away | `secrets.grant` |
| `pipelines start-flight <pipeline>` | `pipelinesStartFlight` | Start a Flight of a pipeline | `pipelines.run` |
| `pipelines trash-pipeline <pipeline>` | `pipelinesTrashPipeline` | Move a pipeline to the trash | `pipelines.admin` |
| `pipelines unarchive-pipeline <pipeline>` | `pipelinesUnarchivePipeline` | Take a pipeline out of the archive | `pipelines.admin` |
| `pipelines update-pipeline <pipeline>` | `pipelinesUpdatePipeline` | Change a pipeline | `pipelines.admin` |
| `pipelines validate-definition` | `pipelinesValidateDefinition` | Check the text of a pipeline definition without running it | `pipelines.read` |

### projects

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `projects create-project` | `createProject` | Make a Project | `project.create` |
| `projects delete-project <project>` | `deleteProject` | Delete a Project that holds nothing | `project.delete` |
| `projects delete-project-variable <project> <variable>` | `deleteProjectVariable` | Delete a variable of a Project | `variables.write` |
| `projects delete-variable <variable>` | `deleteVariable` | Delete a variable of the Organization | `variables.manage` |
| `projects get-organization-variables` | `getOrganizationVariables` | List the Organization's variables | `variables.read` |
| `projects get-project <project>` | `getProject` | Read a Project | `project.read` |
| `projects get-project-settings` | `getProjectSettings` | Read the Organization's settings of its Projects | `project.read` |
| `projects get-project-variables <project>` | `getProjectVariables` | Read the variables in force in a Project | `variables.read` |
| `projects get-variable-history <variable>` | `getVariableHistory` | Read what a variable was | `variables.read` |
| `projects list-project-resources <project>` | `listProjectResources` | List what a Project holds | `project.read` |
| `projects list-projects` | `listProjects` | List the Projects of an Organization | `project.read` |
| `projects move-project-resource <project> <resource>` | `moveProjectResource` | Move a resource to another Project | `project.manage` |
| `projects move-project-resources <project>` | `moveProjectResources` | Move several resources to another Project | `project.manage` |
| `projects resolve-project-path` | `resolveProjectPath` | Find the Project at a path | `project.read` |
| `projects set-project-variable <project> <variable>` | `setProjectVariable` | Set a variable of a Project | `variables.write` |
| `projects set-variable <variable>` | `setVariable` | Set a variable of the Organization | `variables.manage` |
| `projects set-variable-lock <variable>` | `setVariableLock` | Lock or unlock a variable of the Organization | `variables.manage` |
| `projects update-project <project>` | `updateProject` | Rename, move, archive or restore a Project | `project.manage` |

### registry

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `registry delete-manifest <repository-id> <digest>` | `registryDeleteManifest` | Delete a manifest | `registry.delete` |
| `registry end-upload <upload-id>` | `registryEndUpload` | End an upload under way | `registry.uploads` |
| `registry get-repository <repository-id>` | `registryGetRepository` | Read an image repository | `registry.read` |
| `registry list-manifests <repository-id>` | `registryListManifests` | List the manifests of an image repository | `registry.read` |
| `registry list-repositories` | `registryListRepositories` | List the image repositories | `registry.read` |
| `registry list-tags <repository-id>` | `registryListTags` | List the tags of an image repository | `registry.read` |
| `registry list-uploads` | `registryListUploads` | List the uploads under way | `registry.uploads` |

### toggles

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `toggles archive-toggle <project> <toggle>` | `togglesArchiveToggle` | Archive a toggle | `toggles.manage` |
| `toggles create-toggle <project>` | `togglesCreateToggle` | Make a toggle in a Project | `toggles.manage` |
| `toggles evaluate <project> <environment>` | `togglesEvaluate` | Evaluate a toggle in an environment for a context | `toggles.read` |
| `toggles get-state <project> <toggle> <environment>` | `togglesGetState` | Read the state of a toggle in an environment | `toggles.read` |
| `toggles get-toggle <project> <toggle>` | `togglesGetToggle` | Read a toggle | `toggles.read` |
| `toggles list-project-toggles <project>` | `togglesListProjectToggles` | List the toggles of a Project | `toggles.read` |
| `toggles list-toggles` | `togglesListToggles` | List the toggles of an Organization across its Projects | `toggles.read` |
| `toggles set-state <project> <toggle> <environment>` | `togglesSetState` | Set the state of a toggle in an environment | `toggles.manage` |
| `toggles update-toggle <project> <toggle>` | `togglesUpdateToggle` | Change the description of a toggle | `toggles.manage` |

### vault

| Command | Operation | What it does | Permission |
|---|---|---|---|
| `vault get-entry <entry>` | `vaultGetEntry` | Read an entry of the vault | `vault.read` |
| `vault list-entries` | `vaultListEntries` | List the entries of the vault | `vault.read` |

### Operations with no command

| Operation | Why it has none |
|---|---|
| `addDeployKey` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `addIdentityConnection` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `addMemberSSHKey` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `appendStationObject` | route of a Station, which signs its own requests |
| `beginOrganizationDeletion` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `changeMemberRole` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `claimStationItems` | route of a Station, which signs its own requests |
| `commitStationObject` | route of a Station, which signs its own requests |
| `confirmInstallationRoleReplica` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `confirmRoleReplica` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `createDelegation` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `createInstallationRoleServer` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `createOrganization` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `createPersonalToken` | the operation issues a credential, and a credential never makes another |
| `createServiceAccountToken` | the operation issues a credential, and a credential never makes another |
| `dropStationItems` | route of a Station, which signs its own requests |
| `finishInvitation` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishInvitationWithPasskey` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishMemberPasskey` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `finishMemberRecovery` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishMemberSignIn` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishMemberStepUp` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `finishOperatorPasskey` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `finishOperatorSetup` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishOperatorSignIn` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishOperatorStepUp` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `finishProviderTrip` | open route: it needs no credential and is not an operation of a signed-in caller |
| `finishStationItem` | route of a Station, which signs its own requests |
| `forgetFormerMember` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `getContract` | open route: it needs no credential and is not an operation of a signed-in caller |
| `getHealth` | open route: it needs no credential and is not an operation of a signed-in caller |
| `getInstallation` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getInstallationRoleReplica` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getInstallationRoleServer` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getInstallationTrailEntry` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getMemberMe` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `getOperatorMe` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getOrganization` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getOrganizationDeletion` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `getReadiness` | open route: it needs no credential and is not an operation of a signed-in caller |
| `getRoleSelf` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `gitCreateMirror` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitCreateOrgRefRule` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitCreateRefRule` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitDeleteOrgRefRule` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitDeleteRefRule` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitFinishMirrorPush` | route of a Station, which signs its own requests |
| `gitGetMirrorPush` | route of a Station, which signs its own requests |
| `gitPurgeRepository` | only a signed-in person may call it: A purge of a repository cannot be undone. |
| `gitSetDefaultBranchPush` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitUpdateOrgRefRule` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `gitUpdateRefRule` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `inviteMember` | the operation issues a credential, and a credential never makes another |
| `issueInstallationRoleJoinCode` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `issueRoleJoinCode` | the operation issues a credential, and a credential never makes another |
| `issueStationJoinCode` | the operation issues a credential, and a credential never makes another: a signed-in person may call it, or a token a person gave a delegation for it |
| `joinRole` | open route: it needs no credential and is not an operation of a signed-in caller |
| `joinStation` | open route: it needs no credential and is not an operation of a signed-in caller |
| `listInstallationRoleReplicas` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listInstallationRoleServers` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listInstallationTrail` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listInstallationTrailKinds` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listMemberIdentities` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `listMemberPasskeys` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `listMemberSSHKeys` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `listMemberSessions` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `listOperatorPasskeys` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listOperatorSessions` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listOrganizationOwners` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listOrganizations` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `listSignInProviders` | open route: it needs no credential and is not an operation of a signed-in caller |
| `openAuditTrailEntryPrivate` | only a signed-in person may call it: It opens personal data that the trail keeps sealed. |
| `ping` | open route: it needs no credential and is not an operation of a signed-in caller |
| `pingFinishStationEcho` | route of a Station, which signs its own requests |
| `pingGetStationEcho` | route of a Station, which signs its own requests |
| `pipelinesCreateSecretGrant` | a signed-in person may call it, or a token a person gave a delegation for it: it asks for a recent passkey, which a token does not otherwise carry |
| `pipelinesDivideStep` | route of a Station, which signs its own requests |
| `pipelinesFinishPlan` | route of a Station, which signs its own requests |
| `pipelinesFinishStep` | route of a Station, which signs its own requests |
| `pipelinesHeldPlan` | route of a Station, which signs its own requests |
| `pipelinesHeldStep` | route of a Station, which signs its own requests |
| `pipelinesPurgePipeline` | only a signed-in person may call it: A purge of a pipeline cannot be undone. |
| `pipelinesReadInput` | route of a Station, which signs its own requests |
| `pipelinesSetCredential` | a signed-in person may call it, or a token a person gave a delegation for it: it asks for a recent passkey, which a token does not otherwise carry |
| `pipelinesSetSecretRefs` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `readInvitation` | open route: it needs no credential and is not an operation of a signed-in caller |
| `registryDeleteRepository` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `reissueInvitation` | the operation issues a credential, and a credential never makes another |
| `reissueOwnerInvitation` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `rejectInstallationRoleReplica` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `rejectPendingInstallationRoleReplicas` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `releaseStationItem` | route of a Station, which signs its own requests |
| `removeIdentityConnection` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `removeMember` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `removeMemberIdentity` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `removeMemberPasskey` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `removeMemberSSHKey` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `removeOperatorPasskey` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `renameMember` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `renewStationItem` | route of a Station, which signs its own requests |
| `replaceIdentityConnectionCredentials` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `resumeOrganization` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `revokeInstallationRoleReplica` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `revokeInstallationRoleServer` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `revokeMemberSession` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `revokeOperatorSession` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `revokeRoleServer` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `rotateRoleKey` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `rotateStationKey` | route of a Station, which signs its own requests |
| `setStationPoolInstalls` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `setStationPoolServes` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `signOutMember` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `signOutOperator` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `startIdentityLink` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `startInvitation` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startInvitationWithPasskey` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startInvitationWithProvider` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startMemberPasskey` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `startMemberRecovery` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startMemberSignIn` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startMemberStepUp` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `startOperatorPasskey` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `startOperatorSetup` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startOperatorSignIn` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startOperatorStepUp` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `startProviderSignIn` | open route: it needs no credential and is not an operation of a signed-in caller |
| `startProviderStepUp` | a signed-in person's route outside every Organization: it takes the session cookie, not a token |
| `startStationObject` | route of a Station, which signs its own requests |
| `suspendOrganization` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `togglesRemoveToggle` | only a signed-in person may call it: Removing a toggle is a protected change: it frees its key, and it takes toggles.protect and a passkey, which a token does not carry. |
| `togglesSetProtectedState` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `turnOffIdentityConnection` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `turnOnIdentityConnection` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `updateProjectSettings` | only a signed-in person may call it: It can make the public resources of a Project readable by anyone, which weakens its security. |
| `uploadStationObjectPart` | route of a Station, which signs its own requests |
| `vaultChangeEntry` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `vaultCreateEntry` | a signed-in person may call it, or a token a person gave a delegation for it: it asks for a recent passkey, which a token does not otherwise carry |
| `vaultRemoveEntry` | only a signed-in person may call it: it asks for a recent passkey, which a token does not carry |
| `voidInstallationRoleJoinCode` | an operator's route outside every Organization: the command line makes no commands for these yet |
| `watch` | stream: it has no one-shot command |
| `withdrawInvitation` | a signed-in person may call it, or a token a person gave a delegation for it: it asks for a recent passkey, which a token does not otherwise carry |
<!-- reference:end -->
