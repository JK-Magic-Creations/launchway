package git

import (
	"context"
	"embed"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "git"

// TargetRepository is the kind of target of every entry about a repository, and TargetServer of every entry about a Git server.
const (
	TargetRepository = "git.repository"
	TargetServer     = "git.server"
	// TargetDisk is the target of an entry about an Organization's repositories on disk as a whole; its id is the Organization's.
	TargetDisk = "git.disk"
)

// The kinds of entry the module records.
const (
	KindCreated              entry.Kind = "git.repository_created"
	KindRenamed              entry.Kind = "git.repository_renamed"
	KindVisibilityChanged    entry.Kind = "git.repository_visibility_changed"
	KindDefaultBranchChanged entry.Kind = "git.repository_default_branch_changed"
	KindArchived             entry.Kind = "git.repository_archived"
	KindUnarchived           entry.Kind = "git.repository_unarchived"
	KindTrashed              entry.Kind = "git.repository_trashed"
	KindRestored             entry.Kind = "git.repository_restored"
	KindPurged               entry.Kind = "git.repository_purged"
	KindPurging              entry.Kind = "git.repository_purging"
	KindOldNameReleased      entry.Kind = "git.repository_old_name_released"
	KindOldNameExpired       entry.Kind = "git.repository_old_name_expired"
	KindServerRegistered     entry.Kind = "git.server_registered"
	KindPushRefUpdated       entry.Kind = "git.push_ref_updated"
	KindDiskRefused          entry.Kind = "git.disk_removal_refused"
	KindStorageAsked         entry.Kind = "git.repository_storage_asked"
	KindDiskGaveUp           entry.Kind = "git.disk_job_gave_up"
	KindDiskReconciled       entry.Kind = "git.disk_reconciled"
	KindImported             entry.Kind = "git.repository_imported"
)

func kinds() []entry.Spec {
	name := entry.Field{Name: "name", Type: entry.FieldString, Max: nameBound}
	from := func(n int) entry.Field { return entry.Field{Name: "from", Type: entry.FieldString, Max: n} }
	to := func(n int) entry.Field { return entry.Field{Name: "to", Type: entry.FieldString, Max: n} }
	return append(refRuleKinds(), []entry.Spec{
		{Kind: KindCreated, Explain: "A repository was made.", Fields: []entry.Field{
			name, {Name: "visibility", Type: entry.FieldString}, {Name: "default_branch", Type: entry.FieldString, Max: branchBound},
			{Name: "git_server", Type: entry.FieldString, Max: 36},
		}},
		{Kind: KindRenamed, Explain: "A repository was renamed; its old name leads to it until another repository takes it.",
			Fields: []entry.Field{from(nameBound), to(nameBound)}},
		{Kind: KindDefaultPushChanged, Explain: "An Owner changed who may push to the default branch of a repository: restricted to maintainers and Owners, or open to everyone who may push. An opened one is restricted again when another branch becomes the default one.", Fields: []entry.Field{from(0), to(0)}},
		{Kind: KindVisibilityChanged, Explain: "The visibility of a repository was changed.", Fields: []entry.Field{from(0), to(0)}},
		{Kind: KindDefaultBranchChanged, Explain: "The default branch of a repository was changed.",
			Fields: []entry.Field{from(branchBound), to(branchBound)}},
		{Kind: KindArchived, Explain: "A repository was archived."},
		{Kind: KindUnarchived, Explain: "A repository was taken out of the archive."},
		{Kind: KindTrashed, Explain: "A repository was moved to the trash.", Fields: []entry.Field{name}},
		{Kind: KindRestored, Explain: "A repository was restored from the trash, under the name given.",
			Fields: []entry.Field{name, from(nameBound)}},
		{Kind: KindPurging, Explain: "A repository of the trash is being purged: one batch of its pull requests was erased, how many so far, and the next is queued.", Fields: []entry.Field{name, {Name: "pulls", Type: entry.FieldInt}}},
		{Kind: KindPurged, Explain: "A repository of the trash was removed for good, with its pull requests: how many.", Fields: []entry.Field{name, {Name: "pulls", Type: entry.FieldInt}}},
		{Kind: KindOldNameReleased, Explain: "An old name of a repository was released: it leads nowhere and is free to take.",
			Fields: []entry.Field{name}},
		{Kind: KindOldNameExpired, Explain: "An old name of a repository ended after the days set, when another repository took it.",
			Fields: []entry.Field{name}},
		{Kind: KindServerRegistered, Explain: "A Git server was registered to hold repositories of the Organization.", Fields: []entry.Field{
			name, {Name: "run_by", Type: entry.FieldString}, {Name: "state", Type: entry.FieldString}, {Name: "default", Type: entry.FieldBool},
		}},
		{Kind: KindPushRefUpdated, Explain: "A push acknowledged a ref update: ref_1 to ref_6 hold the unpadded base64url ref name; way is SSH's, with its key, or how a commit of files was asked for. A commit a job recorded names who made it (by) and a pull request not opened.", Fields: []entry.Field{
			{Name: "ref_encoding", Type: entry.FieldString, Max: len(transportRefEncoding)},
			{Name: "ref_1", Type: entry.FieldString, Max: transportRefPartBytes}, {Name: "ref_2", Type: entry.FieldString, Max: transportRefPartBytes},
			{Name: "ref_3", Type: entry.FieldString, Max: transportRefPartBytes}, {Name: "ref_4", Type: entry.FieldString, Max: transportRefPartBytes},
			{Name: "ref_5", Type: entry.FieldString, Max: transportRefPartBytes}, {Name: "ref_6", Type: entry.FieldString, Max: transportRefPartBytes},
			{Name: "old", Type: entry.FieldString, Max: 64}, {Name: "new", Type: entry.FieldString, Max: 64},
			{Name: "way", Type: entry.FieldString, Max: 16}, {Name: "key", Type: entry.FieldString, Max: 64},
			{Name: "by_kind", Type: entry.FieldString, Max: 32}, {Name: "by", Type: entry.FieldUUID}, {Name: "pull_not_opened", Type: entry.FieldBool},
		}},
		{Kind: KindCommitUnsettled, Explain: "A commit of files was given to Git, its request ended before it was recorded, and for a day Git could not be asked whether the branch holds it: the commit, the branch and who made it.",
			Fields: append(refNameFields(), entry.Field{Name: "old", Type: entry.FieldString, Max: 64}, entry.Field{Name: "new", Type: entry.FieldString, Max: 64},
				entry.Field{Name: "by_kind", Type: entry.FieldString, Max: 32}, entry.Field{Name: "by", Type: entry.FieldUUID})},
		{Kind: KindImported, Explain: "A repository was imported onto the disk and proved: every ref on disk equals the ref given, and Git's full check of the repository passed.",
			Fields: []entry.Field{{Name: "refs", Type: entry.FieldInt}, {Name: "compared", Type: entry.FieldInt},
				{Name: "pack_bytes", Type: entry.FieldInt}, {Name: "resumed", Type: entry.FieldBool}}},
		{Kind: KindMirrorCreated, Explain: "A push mirror was made for a repository: where it pushes, the store its credential is in and the name it has there (never the credential) and the pool of Stations that pushes.",
			Fields: []entry.Field{{Name: "repository", Type: entry.FieldUUID}, {Name: "url", Type: entry.FieldString, Max: 256}, {Name: "store", Type: entry.FieldString, Max: 64}, {Name: "key", Type: entry.FieldString, Max: 256}, {Name: "pool", Type: entry.FieldUUID},
				{Name: "prune", Type: entry.FieldString, Max: 16}, {Name: "allow_internal", Type: entry.FieldBool}}},
		{Kind: KindMirrorChanged, Explain: "The settings of a push mirror were changed: what they are now, the address and the pool from before, and whether another credential was named (never the credential), with the ref prefixes it copies and copied.",
			Fields: []entry.Field{{Name: "url", Type: entry.FieldString, Max: 256}, {Name: "store", Type: entry.FieldString, Max: 64}, {Name: "key", Type: entry.FieldString, Max: 256}, {Name: "pool", Type: entry.FieldUUID}, {Name: "enabled", Type: entry.FieldBool},
				{Name: "prune", Type: entry.FieldString, Max: 16}, {Name: "allow_internal", Type: entry.FieldBool}, {Name: "old_url", Type: entry.FieldString, Max: 256}, {Name: "old_pool", Type: entry.FieldUUID}, {Name: "credential_changed", Type: entry.FieldBool}, {Name: "refs", Type: entry.FieldString, Max: entry.MaxStringMax}, {Name: "old_refs", Type: entry.FieldString, Max: entry.MaxStringMax}, {Name: "refs_widened", Type: entry.FieldBool}}},
		{Kind: KindMirrorDeleted, Explain: "A push mirror was removed.", Fields: []entry.Field{{Name: "repository", Type: entry.FieldUUID}}},
		{Kind: KindMirrorDisabled, Explain: "A push mirror was turned off by the module, with the reason: its repository went to the trash.",
			Fields: []entry.Field{{Name: "reason", Type: entry.FieldString, Max: 64}}},
		{Kind: KindMirrorQueued, Explain: "The push of a mirror was queued for the Stations of its pool.",
			Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "repository", Type: entry.FieldUUID}, {Name: "attempt", Type: entry.FieldInt}}},
		{Kind: KindMirrorNoPool, Explain: "A push mirror was put to rest because its pool of Stations is gone; it is pushed again when a person gives it another pool.",
			Fields: []entry.Field{{Name: "repository", Type: entry.FieldUUID}, {Name: "pool", Type: entry.FieldUUID}, {Name: "reason", Type: entry.FieldString, Max: 64}}},
		{Kind: KindMirrorNoSource, Explain: "A push mirror was put to rest because the installation has no address its Stations read repositories from; it is pushed again when a person changes it or asks for a push.",
			Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "reason", Type: entry.FieldString, Max: 80}}},
		{Kind: KindMirrorPushed, Explain: "A Station pushed a mirror and reported that it did.",
			Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "result_code", Type: entry.FieldString, Max: 64}}},
		{Kind: KindMirrorFailed, Explain: "The push of a mirror failed, or was lost; it is tried again after the backoff.",
			Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "result_code", Type: entry.FieldString, Max: 64}, {Name: "attempts", Type: entry.FieldInt}, {Name: "next_due_at", Type: entry.FieldTime}}},
		{Kind: KindDiskRefused, Explain: "A job asked to remove a repository from disk and its record exists, so nothing was removed."},
		{Kind: KindStorageAsked, Explain: "A person asked the Git server again for a repository it had not made."},
		{Kind: KindDiskGaveUp, Explain: "A disk job failed its last attempt and gave up; the repository on disk is as it was, and the reconciler or an operator makes it right.",
			Fields: []entry.Field{{Name: "wanted", Type: entry.FieldString, Max: 16}, {Name: "attempts", Type: entry.FieldInt}}},
		{Kind: KindDiskReconciled, Explain: "A pass of the disk reconciler found repositories missing on disk (it queued their making) or directories with no record (it removed nothing); orphan_ids holds the first of them.",
			Fields: []entry.Field{{Name: "checked", Type: entry.FieldInt}, {Name: "missing", Type: entry.FieldInt}, {Name: "unreadable", Type: entry.FieldInt},
				{Name: "orphans", Type: entry.FieldInt}, {Name: "orphan_ids", Type: entry.FieldString, Max: orphanIDsBound}}},
	}...)
}

// Module is the Git hosting module: hand it to the server's set of modules (module.Load). Config holds its limits; the defaults
// fill what it leaves at zero.
type Module struct {
	Config Config
	// Disk is the link to the disk of the platform's Git server (NewDiskLink), which the server sets once the Git transport has made
	// its storage. With it the module makes and removes the repositories on disk, by jobs, as their records come and go, and erases
	// an Organization's repositories from disk when the Organization is deleted. Nil keeps records only.
	Disk *DiskLink
	// Elsewhere says, on a server with no Disk, whether repositories of the platform's Git server are kept on the disk of another server: the
	// deletion of an Organization then waits for that server, which alone can remove them. Nil says there is no such server.
	Elsewhere func(ctx context.Context) (bool, error)
	// Peer is given to a server with no Disk that can ask the server that has it (peer.Client): the module then reads and commits
	// through it, and makes a repository by the same job, which the server with the disk runs.
	Peer Browser
	// SecretsReach says which refs the secrets of a pipeline may be used on and are given on (SecretsReach), which the server gives from the
	// part that keeps the pipelines.
	// With none, an agent writes only to refs that a rule covers.
	SecretsReach SecretsReach
}

// Manifest says what the module brings: its tables, its part of the contract, its kinds of entry and its part in the deletion
// of an Organization.
func (m Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Hosts the Git repositories of an Organization: their names, settings, trash and the Git servers that hold them.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		// A merge is a decision. Whether the caller could make it is said beside the answer to whether it can be made (gitGetPullMergeability).
		Decisions: []string{PermissionMerge},
		Asks:      []string{PermissionPulls, permissionPush, permissionOpenPull, permissionPushDefault, permissionRunPipelines, permissionReadPipelines, PermissionMerge, permissionPlace},
		Records:   append(append(kinds(), pullKinds()...), append(append(append(pullReviewKinds(), pullMergeKinds()...), pullTestKinds()...), pullThreadKinds()...)...),
		Resources: []projects.KindDecl{{Name: resourceRepository, Explain: "A Git repository of the Organization.", Read: PermissionRead}},
		Graph: module.GraphDecl{Nodes: []module.GraphNodeKind{{Name: resourceKind, Explain: "A Git repository of the Organization, by its id.",
			Props: []module.GraphProp{{Name: "name", Type: module.GraphString, Max: 100}}}}},
		PlaceJob: KindPlace,
		Sealed: []module.SealedColumn{{Table: "git.pull_requests", Column: "body_sealed"}, {Table: "git.pull_reviews", Column: "body_sealed"}, {Table: "git.pull_reviews", Column: "dismissed_reason_sealed"},
			{Table: "git.pull_threads", Column: "lines_sealed"}, {Table: "git.pull_comments", Column: "body_sealed"}},
		Lookups:       []module.LookupKind{{Kind: LookupRepository, Explain: "Whether an id names a live repository of the Organization, and its name; by key, whether an address is one of this server's own Git, and which repository of the Organization it is."}, {Kind: LookupCommitOnRef, Explain: "Whether a branch of a repository has a commit in its history now, or a tag points at it, by the key of the three."}},
		Reports:       []module.ReportKind{{Kind: ReportPullCheck, Explain: "What a run for a pull request came to, of the pipeline and of each step: kept as a check of the pull request, which the rules of its target branch may ask for before a merge."}},
		Subscriptions: []module.Subscription{{Signal: SignalRefUpdated, Job: KindPullFollow}},
		Signals: []module.SignalKind{{Kind: SignalRemoved, Explain: "A repository was removed for good: its id, so that what is linked to it can let go."}, {Kind: SignalRefUpdated, Explain: "A push moved a ref of a repository: the repository, the full ref, the commits it moved from and to and the paths the move changed (or that they are unknown)."},
			{Kind: SignalPullTestMerge, Explain: "The change of a pull request was merged with its target to be tested: the repository, the pull request, the commit of the change, the one of the target and the merge, the paths the pull request changes, and who made the change."}},
		Jobs: []module.JobKind{
			{Kind: KindPlace, Explain: "Gives a page of the repositories that have no place in a Project one, in the default Project, and queues itself while there are more."},
			{Kind: KindDiskSync, Long: true,
				Explain: "Brings one repository on disk to what its record says: makes it for a new repository, removes it for a purged one."},
			{Kind: KindReconcile, Long: true,
				Explain: "Compares one Organization's repository records with its disk, a page at a time: queues the making of a repository that is missing, reports directories with no record, removes nothing."},
			{Kind: KindMaintain, Long: true,
				Explain: "Packs one repository on disk after pushes to it, when it has gathered enough loose objects or packs; one waits for a repository at a time."},
			{Kind: KindPullFollow, Explain: "Gives the live pull requests that name the branch a push moved their next revision, in a unit of its own after the push was recorded: the push record touches no pull request. It heeds the push's number, so pushes that arrive late or twice change nothing."},
			{Kind: KindPullSettle, Explain: "Takes a page of the revisions that pushes gave the pull requests of a repository and queues the read of their history; it reads no Git."},
			{Kind: KindPullRead, Long: true,
				Explain: "Reads, for a page of those revisions, whether each push rewrote history and the merge base, with no transaction open and under a time of its own, and writes what it found in one short unit; a revision it cannot read yet stays pending and is tried again."},
			{Kind: KindPullTest, Long: true,
				Explain: "Merges the change of a pull request with its target, with no transaction open, keeps the merge under a ref of the server's own and tells the modules that test it. It says nothing of a change that has conflicts, and the branches stay where they are."},
			{Kind: KindRepositoryPurge, Explain: "Erases the next batch of the pull requests of a repository that is being purged and queues the next, and removes the repository after the last."},
			{Kind: KindPullRetip, Long: true,
				Explain: "Reads the two branches of a pull request that was just opened or reopened, with no transaction open, and gives it the revision of a push that landed between the read that made it and its commit; it writes nothing when the pull request is closed or has since been moved by a push."},
			{Kind: KindPullBranch, Long: true,
				Explain: "Reads where a branch is after a push to it was followed, with no transaction open, and brings every live pull request that names it there in one statement: pushes can be numbered in another order than Git made them in. One job for a branch and a push, whatever the number of pull requests."},
			{Kind: KindPullPlace, Long: true,
				Explain: "Looks, after a push was read, for the lines that the comments on a pull request are about: with no transaction open it reads what changed in each file, and one short unit writes where the lines are now, or that they were changed or are gone. A storage that does not answer is tried again; until then the comments say that their place is pending."},
			{Kind: KindCommitSettle, Long: true,
				Explain: "Records a commit of files made through the API whose request ended before it did: it asks Git, with no transaction open, whether the branch holds the commit, and records the push for the one who made it. It does nothing for a commit that is recorded, which is nearly every one."},
			{Kind: KindMirrorRetry, Explain: "Queues the push of a mirror whose backoff after a failed push is over."},
			{Kind: KindMirrorInterval, Explain: "Pushes a mirror again when its interval is over, and queues the next run; a mirror has one schedule."},
			{Kind: KindMirrorResync, Explain: "Ends a job an older build queued for the interval of a mirror, and sees that the mirror has its one schedule."},
			{Kind: KindMirrorLost, Explain: "Fails the push of a mirror whose item the queue lost, so it is tried again after the backoff."},
		},
		Items: []module.ItemKind{{Kind: KindMirrorPush, OnLost: KindMirrorLost,
			Explain: "A push of one repository to a mirror: the Station reads the repository from this server with a credential for that repository and that item, resolves the mirror's credential in its own stores, pushes, and reports a result code."}},
		Settings: []module.Setting{
			{Name: SettingMaxRepositories, Explain: "How many repositories an Organization may hold, those in the trash not counted.", Class: blob.ClassOperational,
				Type: module.SettingInt, Default: "10000", Min: 1, Max: 1000000, Organization: true},
			{Name: SettingCreatesPerMinute, Explain: "How many repositories an Organization may make in a minute.", Class: blob.ClassOperational,
				Type: module.SettingInt, Default: "60", Min: 1, Max: 10000, Organization: true},
		},
		Bookkeeping: []work.Bookkeeping{
			{Table: "git.commit_intents", Reason: "a note, kept for minutes, of a commit that is about to be recorded: the record of the push is its entry"},
			{Table: "git.branch_pushes", Reason: "a note of who pushed each branch last, kept with the push: the record of the push is its entry"},
			{Table: "git.push_mirror_schedules", Reason: "when the interval of a push mirror is next due, kept by its job: each push it leads to has its own entry"},
			{Table: "git.pull_checks", Reason: "what the last run of each pipeline came to for a pull request, as the run reported it: the run has its own entries"},
			{Table: "git.pull_viewed", Reason: "what a person has read of a pull request, for their own eyes: it changes nothing of the pull request, and a ledger of who read what is not wanted"},
			{Table: "git.repository_storage", Reason: "where the disk job stands with a repository, kept while it is not made: the making of the repository is its entry"},
		},
		Participant: m.participant(),
	}
}

// Start binds a handler to every operation of the contract.
func (m Module) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, false, nil)
}

// pullJobs binds the jobs of pull requests and of the purge of a repository.
func (h *Hosting) pullJobs(kit *module.Kit) error {
	return errors.Join(
		kit.Job(KindPullFollow, h.followPush, jobs.KindOptions{}),
		kit.Job(KindPullSettle, h.settlePulls, jobs.KindOptions{}),
		kit.JobLong(KindPullRead, h.readPulls, jobs.KindOptions{Timeout: settleReadTime, Needs: NeedsRepositories}),
		kit.JobLong(KindPullRetip, h.retipPull, jobs.KindOptions{Timeout: settleReadTime, Needs: NeedsRepositories}),
		kit.JobLong(KindPullBranch, h.settleBranch, jobs.KindOptions{Timeout: settleReadTime, Needs: NeedsRepositories}),
		kit.JobLong(KindPullTest, h.testPull, jobs.KindOptions{Timeout: settleReadTime, Needs: NeedsRepositories}),
		kit.Job(KindRepositoryPurge, h.purgeJob, jobs.KindOptions{}),
		kit.JobLong(KindCommitSettle, h.settleCommit, jobs.KindOptions{Timeout: settleReadTime, Needs: NeedsRepositories}),
		kit.JobLong(KindPullPlace, h.placeThreads, jobs.KindOptions{Timeout: settleReadTime, Needs: NeedsRepositories}),
	)
}

// mirrorJobs binds the jobs of push mirrors.
func (h *Hosting) mirrorJobs(kit *module.Kit) error {
	return errors.Join(
		kit.Job(KindMirrorRetry, h.retryMirror, jobs.KindOptions{}),
		kit.Job(KindMirrorLost, h.lostMirror, jobs.KindOptions{}),
		kit.Job(KindMirrorInterval, h.intervalMirror, jobs.KindOptions{}),
		kit.Job(KindMirrorResync, h.endResyncChain, jobs.KindOptions{}),
	)
}

// askThrough gives the Hosting the questions it asks of what the actor of a unit holds, unless a test gave them.
func (h *Hosting) askThrough(kit *module.Kit) {
	if h.maintainer == nil {
		h.maintainer = func(ctx context.Context, u *work.Unit) (bool, error) { return kit.Authorize(ctx, u, PermissionPulls) }
	}
	if h.holds == nil {
		h.holds = kit.AuthorizeFor
	}
	if h.may == nil {
		h.may = kit.Authorize
	}
	if h.memberHolds == nil {
		h.memberHolds = kit.MemberHolds
	}
}

// start is Start; recordsOnly lets a repository of the platform's Git server be made with no disk, which only the tests of the
// module's records ask for (export_test.go): the server never does.
func (m Module) start(kit *module.Kit, recordsOnly bool, tune func(*Hosting)) error {
	h, err := New(m.Config)
	if err != nil {
		return err
	}
	h.recordsOnly, h.secretsReach = recordsOnly, m.SecretsReach
	if tune != nil {
		tune(h)
	}
	if err = h.takeRepositories(m, kit); err != nil {
		return err
	}
	h.takeFromKit(kit)
	h.askThrough(kit)
	if kj := kit.Jobs(); kj != nil && h.jobs == nil {
		h.jobs, h.log = kj, kit.Logger()
	}
	if err = errors.Join(kit.Lookup(LookupRepository, h.lookupRepository), kit.LookupByKey(LookupRepository, h.lookupAddress), kit.Lookup(LookupCommitOnRef, byKeyOnly), kit.LookupByKey(LookupCommitOnRef, h.lookupCommitOnRef), kit.Report(ReportPullCheck, h.takePullCheck)); err != nil {
		return err
	}
	r := kit.API()
	return errors.Join(
		h.pullJobs(kit),
		h.mirrorJobs(kit),
		kit.Job(KindPlace, h.placeJob, jobs.KindOptions{}),
		api.HandleOrg(r, "gitListMirrors", h.listMirrors),
		api.HandleOrg(r, "gitCreateMirror", h.createMirror),
		api.HandleOrg(r, "gitGetMirror", h.getMirror),
		api.HandleOrg(r, "gitUpdateMirror", h.updateMirror),
		api.HandleOrg(r, "gitDeleteMirror", h.deleteMirror),
		api.HandleOrg(r, "gitSyncMirror", h.syncMirror),
		h.refRuleRoutes(r),
		api.HandleOrg(r, "gitGetMirrorPush", h.heldMirrorPush),
		api.HandleOrg(r, "gitFinishMirrorPush", h.finishMirrorPush),
		kit.JobLong(KindDiskSync, h.diskSync, jobs.KindOptions{Needs: NeedsRepositories}),
		kit.JobLong(KindReconcile, h.reconcile, jobs.KindOptions{Needs: NeedsRepositories}),
		kit.JobLong(KindMaintain, h.maintain, jobs.KindOptions{Timeout: maintainJobTime, Needs: NeedsRepositories}),
		api.HandleOrg(r, "gitReconcileDisk", h.reconcileDisk),
		api.HandleOrg(r, "gitPrepareRepository", h.prepareRepository),
		api.HandleOrg(r, "gitListRefs", h.listRefs),
		h.refWriteRoutes(r),
		api.HandleOrg(r, "gitListCommits", h.listCommits),
		api.HandleOrg(r, "gitGetCommit", h.getCommit),
		api.HandleOrg(r, "gitListTree", h.listTree),
		api.HandleOrg(r, "gitGetBlob", h.getBlob),
		api.HandleOrgFile(r, "gitGetRawFile", h.getRaw),
		api.HandleOrgSlowFile(r, "gitDownloadArchive", archiveSendTime, h.getArchive),
		api.HandleOrg(r, "gitCompare", h.compare),
		api.HandleOrg(r, "gitGetBlame", h.blame),
		h.bindPulls(r),
		api.HandleOrg(r, "gitCommitFiles", h.commitFiles),
		api.HandleOrgUpload(r, "gitUploadFile", h.uploadFile),
		api.AlsoAsks(r, "gitCommitFiles", "gitOpenPullRequest"),
		api.HandleOrg(r, "gitListRepositories", h.listRepositories),
		api.HandleOrg(r, "gitCreateRepository", h.createRepository),
		api.HandleOrg(r, "gitGetRepository", h.getRepository),
		api.HandleOrg(r, "gitUpdateRepository", h.updateRepository),
		api.HandleOrg(r, "gitSetRepositoryVisibility", h.setVisibility),
		api.HandleOrg(r, "gitSetDefaultBranchPush", h.setDefaultPush),
		api.HandleOrg(r, "gitDeleteRepository", h.deleteRepository),
		api.HandleOrg(r, "gitListTrash", h.listTrash),
		api.HandleOrg(r, "gitRestoreRepository", h.restoreRepository),
		api.HandleOrg(r, "gitPurgeRepository", h.purgeRepository),
		api.HandleOrg(r, "gitReleaseOldName", h.releaseOldName),
		api.HandleOrg(r, "gitListServers", h.listServers),
		api.HandleOrg(r, "gitRegisterServer", h.registerServer),
		kit.Transport("/{org}/{name}", []string{"info/refs", "git-upload-pack", "git-receive-pack"}, h.ValidName, h.decideTransport, h.recordTransport),
		kit.TransportJudge(h.judgePush),
	)
}

// takeRepositories gives the module the way to its repositories: the disk it keeps them on, or the server of the cell that has it.
func (h *Hosting) takeRepositories(m Module, kit *module.Kit) error {
	switch {
	case m.Disk != nil && kit.Jobs() == nil:
		return errors.New("git: the module keeps repositories on disk and the server gave it no job queue")
	case m.Disk != nil:
		h.disk, h.jobs, h.log = m.Disk, kit.Jobs(), kit.Logger()
	case m.Peer != nil && kit.Jobs() == nil:
		return errors.New("git: the module asks another server for repositories and the server gave it no job queue")
	case m.Peer != nil:
		h.browse, h.jobs, h.log = m.Peer, kit.Jobs(), kit.Logger()
		h.heldByPeer = true
	}
	return nil
}

// takeFromKit takes what the kernel gives the module besides its queue: the signals it sends, the sealer of descriptions, the
// Stations, and where the places and the nodes of repositories are kept.
func (h *Hosting) takeFromKit(kit *module.Kit) {
	h.register.places = kit.Projects()
	if g := kit.Graph(); g != nil {
		h.register.graph = g
	}
	h.mayPlace = func(ctx context.Context, u *work.Unit) (bool, error) { return kit.Authorize(ctx, u, permissionPlace) }
	if sig := kit.Signals(); sig != nil {
		h.signals = sig
	}
	if s := kit.Sealer(); s != nil {
		h.sealer = s
	}
	h.stations = kit.Stations()
	if s := kit.Settings(); s != nil {
		h.settings = s
	}
}

// bindPulls binds the operations about pull requests.
func (h *Hosting) bindPulls(r *api.Registry) error {
	return errors.Join(
		api.HandleOrg(r, "gitListPullRequests", h.listPulls),
		api.HandleOrg(r, "gitOpenPullRequest", h.openPull),
		api.HandleOrg(r, "gitGetPullRequest", h.getPull),
		api.HandleOrg(r, "gitUpdatePullRequest", h.updatePull),
		api.HandleOrg(r, "gitClosePullRequest", h.closePull),
		api.HandleOrg(r, "gitReopenPullRequest", h.reopenPull),
		api.HandleOrg(r, "gitGetPullMergeability", h.getMergeability),
		api.HandleOrg(r, "gitListPullChecks", h.listPullChecks),
		api.HandleOrg(r, "gitTestPullRequest", h.testPullAgain),
		api.HandleOrg(r, "gitMergePullRequest", h.mergePull),
		api.HandleOrg(r, "gitListPullRevisions", h.listPullRevisions),
		api.HandleOrg(r, "gitGetPullFiles", h.pullFiles),
		api.HandleOrg(r, "gitGetPullDiff", h.pullDiff),
		api.HandleOrg(r, "gitComparePullRevisions", h.comparePullRevisions),
		api.HandleOrg(r, "gitMarkPullFileViewed", h.markViewed),
		api.HandleOrg(r, "gitApplyPullSuggestions", h.applySuggestions),
		api.HandleOrg(r, "gitListPullThreads", h.listThreads),
		api.HandleOrg(r, "gitStartPullThread", h.startThread),
		api.HandleOrg(r, "gitReplyPullThread", h.replyThread),
		api.HandleOrg(r, "gitResolvePullThread", h.resolveThread),
		api.HandleOrg(r, "gitEditPullComment", h.editComment),
		api.HandleOrg(r, "gitDeletePullComment", h.deleteComment),
		api.HandleOrg(r, "gitListPullReviews", h.listPullReviews),
		api.HandleOrg(r, "gitReviewPullRequest", h.reviewPull),
		api.HandleOrg(r, "gitDismissPullReview", h.dismissReview),
		api.HandleOrg(r, "gitGetPullReviewStanding", h.getReviewStanding),
		api.HandleOrg(r, "gitAskPullReviewer", h.askReviewer),
		api.HandleOrg(r, "gitUnaskPullReviewer", h.unaskReviewer),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the repositories, their old
// names and, when the module keeps a disk, the repositories on disk.
type participant struct {
	batch     int32
	disk      Disk
	diskBatch int
	elsewhere func(ctx context.Context) (bool, error)
}

func (m Module) participant() participant {
	cfg := m.Config.withDefaults()
	p := participant{batch: cfg.EraseBatch, diskBatch: cfg.EraseDiskBatch, elsewhere: m.Elsewhere}
	if m.Disk != nil {
		p.disk = m.Disk
	}
	return p
}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

// Erase is one bounded step of the erasure: the disk first, then the rows, then the disk again. The disk is driven by its own
// directory for the Organization, never by the rows, so it needs none of them and works the same after they are gone. The last
// look at the disk catches a repository that a job already running when the deletion began made in the meantime.
//
// On a server that does not have the disk it does nothing, and says why, while the disk may hold anything of the Organization (waits): the
// rows stay until the server that has the disk removed the directories, and the Organization is not reported deleted before.
func (p participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	if err = p.waits(ctx, e); err != nil {
		return false, err
	}
	if done, err = p.eraseDisk(ctx, e); err != nil || !done {
		return false, err
	}
	if done, err = p.eraseRows(ctx, e); err != nil || !done {
		return false, err
	}
	return p.eraseDisk(ctx, e)
}

// ErrDiskElsewhere means the deletion of an Organization waits for the server that has the disk its repositories are on.
var ErrDiskElsewhere = errors.New("git: its repositories are on the disk of the server with the Git transport (-git-listen), and this server does not have it: " +
	"nothing of the Organization's repositories is erased here, and the deletion goes on by itself once that server runs and has verified its storage")

// waits refuses the erasure on a server without the disk while a repository of the Organization is recorded on the platform's Git server,
// or any repository was ever put on that server's disk: the rows may be gone and a directory still there, and only the server with the disk
// can tell.
func (p participant) waits(ctx context.Context, e *work.Erasure) error {
	if p.disk != nil || p.elsewhere == nil {
		return nil
	}
	used, err := p.elsewhere(ctx)
	if err != nil {
		return err
	}
	if !used {
		err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
			ids, qerr := PlatformRepositories(ctx, tx, e.Organization(), uuid.Nil, endOfTime(), 1)
			used = len(ids) > 0
			return qerr
		})
		if err != nil {
			return err
		}
	}
	if used {
		return ErrDiskElsewhere
	}
	return nil
}

func (p participant) eraseDisk(ctx context.Context, e *work.Erasure) (bool, error) {
	if p.disk == nil {
		return true, nil
	}
	return p.disk.RemoveOrganization(ctx, e.Organization(), p.diskBatch)
}

// eraseRows deletes pull requests of every repository of the Organization a batch at a time, with no pull lock of any repository, which
// every other unit that locks more than one pull request row takes first (the invariant at the top of pullsync.go). That is no breach of it,
// because the Organization is frozen while it runs and no other unit can hold a pull row or the pull lock then: Participant.Erase is called
// only for an Organization whose state is deleting (kernel/work/participant.go, Erasure.Do opens the sweep's own door), and the door refuses
// every other unit on such an Organization, reads and writes (ErrGone: kernel/tenancy/internal/core/door.go:105-121, admit); a unit that
// began before the deletion held the Organization's lock shared (door.go:197, BindOrganizationForWrite), and the step to deleting took it
// exclusively and so waited for every one of them to end (kernel/tenancy/internal/core/lifecycle.go:455, LockOrganizationForChange);
// a push is refused at the transport (kernel/api/transport.go:326), and a job needs the same door. So nothing can wait for these deletes, or
// be waited for by them.
func (p participant) eraseRows(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := gitdb.New(tx)
		aliases, aerr := q.EraseAliases(ctx, gitdb.EraseAliasesParams{OrgID: e.Organization(), Batch: p.batch})
		if aerr != nil {
			return aerr
		}
		// The pull requests go first, a batch of revisions and a batch of pull requests at a time, so that no repository takes thousands of rows
		// with it in one statement.
		if more, perr := p.erasePulls(ctx, q, e.Organization()); perr != nil || more {
			return perr
		}
		repos, rerr := q.EraseRepositories(ctx, gitdb.EraseRepositoriesParams{OrgID: e.Organization(), Batch: p.batch})
		if rerr != nil || repos == int64(p.batch) {
			return rerr
		}
		// Every repository is gone, so no row names a Git server any longer.
		servers, serr := q.EraseServers(ctx, gitdb.EraseServersParams{OrgID: e.Organization(), Batch: p.batch})
		if serr != nil {
			return serr
		}
		if _, ierr := q.EraseCommitIntents(ctx, e.Organization()); ierr != nil {
			return ierr
		}
		_, cerr := q.ErasePushCounters(ctx, e.Organization())
		done = aliases < int64(p.batch) && servers < int64(p.batch)
		return cerr
	})
	return done, err
}

// erasePulls erases a batch of the first table about pull requests that has any left, what hangs on one before it, and says whether there may be
// more.
func (p participant) erasePulls(ctx context.Context, q *gitdb.Queries, org uuid.UUID) (more bool, err error) {
	for _, erase := range []func() (int64, error){
		func() (int64, error) {
			return q.EraseBranchPushes(ctx, gitdb.EraseBranchPushesParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullChecks(ctx, gitdb.ErasePullChecksParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullViewed(ctx, gitdb.ErasePullViewedParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullComments(ctx, gitdb.ErasePullCommentsParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullThreads(ctx, gitdb.ErasePullThreadsParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullReviews(ctx, gitdb.ErasePullReviewsParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullRevisions(ctx, gitdb.ErasePullRevisionsParams{OrgID: org, Batch: p.batch})
		},
		func() (int64, error) {
			return q.ErasePullRequests(ctx, gitdb.ErasePullRequestsParams{OrgID: org, Batch: p.batch})
		},
	} {
		if n, eerr := erase(); eerr != nil || n == int64(p.batch) {
			return true, eerr
		}
	}
	return false, nil
}
