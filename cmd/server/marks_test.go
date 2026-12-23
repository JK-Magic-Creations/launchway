package main

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func builtDocument(t *testing.T) *contract.Document {
	t.Helper()
	doc, err := contract.Parse(builtContract(t))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// everyKind is every kind some part writes to a ledger: those of the Organizations' ledger, which the parts and the modules declare,
// and those of the installation's trail: the tenancy part's, the job queue's, the identity part's, and the one a global route that
// changes something writes for each call.
func everyKind(t *testing.T, doc *contract.Document) map[string]bool {
	t.Helper()
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := declaredKinds(set)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, s := range reg.Kinds() {
		kinds[string(s.Kind)] = true
	}
	for _, k := range tenancy.TrailKinds() {
		kinds[k.Kind] = true
	}
	for _, k := range operate.TrailKinds() {
		kinds[k.Kind] = true
	}
	for _, k := range api.GlobalKinds(doc) {
		kinds[k.Kind] = true
	}
	for _, k := range access.Kinds() {
		kinds[k] = true
	}
	return kinds
}

// Each kind an operation says it records is a kind some part registers: a name that is misspelled, or of a kind that was renamed or
// never made, is found here and not by the reader of the ledger.
func TestADeclaredKindIsOneSomePartRegisters(t *testing.T) {
	doc := builtDocument(t)
	kinds := everyKind(t, doc)
	if len(kinds) < 100 {
		t.Fatalf("only %d kinds are registered", len(kinds))
	}
	listed := 0
	for _, op := range doc.Operations() {
		for _, k := range op.Records {
			listed++
			if !kinds[k] {
				t.Errorf("%s records %s, which no part registers", op.ID, k)
			}
		}
	}
	if listed < 80 {
		t.Errorf("only %d kinds are listed by the operations", listed)
	}
}

// Every operation of the built contract says how harmful it is, and every one that changes something what it records.
func TestEveryOperationOfTheBuiltContractCarriesItsMarks(t *testing.T) {
	doc := builtDocument(t)
	if len(doc.Operations()) < 120 {
		t.Fatalf("only %d operations", len(doc.Operations()))
	}
	for _, op := range doc.Operations() {
		if !slices.Contains(contract.Safeties(), op.Safety) {
			t.Errorf("%s has the safety %q", op.ID, op.Safety)
		}
		if !op.Reads() && !op.RecordsDeclared {
			t.Errorf("%s changes something and does not say what it records", op.ID)
		}
		if !op.Reads() && len(op.Records) == 0 && len(op.RecordsReason) < 20 {
			t.Errorf("%s records nothing of its own and gives no reason", op.ID)
		}
	}
}

// The decisions of the contract are the ones the owner's ruling names: approving, who may do what, credentials, protection and
// policy, and purging. A new decision, or one made a lesser kind of call, changes this list and so is seen by whoever reviews it.
func TestTheDecisionsAreTheOnesTheRulingNames(t *testing.T) {
	want := []string{
		"addDeployKey", "addIdentityConnection", "addMemberSSHKey", "beginOrganizationDeletion", "changeMemberRole", "confirmInstallationRoleReplica", "confirmRoleReplica", "createDelegation",
		"createInstallationRoleServer", "createOrganization", "createPersonalToken", "createRoleServer", "createServiceAccount",
		"createServiceAccountToken", "deliveryArchiveEnvironment", "deliveryCreateEnvironment", "deliveryDeleteEnvironment", "deliveryDeleteTier", "deliveryLiftFreeze", "deliveryOrderEnvironments", "deliveryProtectEnvironment", "deliverySetDefaults", "deliverySetEnvironmentTier", "deliveryUpdateTier", "devicesCreateAssignment", "devicesCreateProfile", "devicesCreateProfileVersion",
		"devicesRetireAssignment", "devicesRetireProfile", "devicesRetireProfileVersion", "devicesUpdateAssignment",
		"devicesUpdateProfile", "finishMemberPasskey", "finishOperatorPasskey", "forgetFormerMember", "gitCreateMirror", "gitCreateOrgRefRule", "gitCreateRefRule", "gitCreateRepository",
		"gitDeleteOrgRefRule", "gitDeleteRefRule", "gitDismissPullReview", "gitGetMirrorPush", "gitMergePullRequest", "gitPurgeRepository",
		"gitRestoreRepository", "gitReviewPullRequest", "gitSetDefaultBranchPush", "gitSetRepositoryVisibility", "gitUnaskPullReviewer", "gitUpdateMirror", "gitUpdateOrgRefRule", "gitUpdateRefRule", "gitUpdateRepository", "inviteMember", "issueInstallationRoleJoinCode",
		"issueRoleJoinCode", "issueStationJoinCode", "pipelinesCreateSecretGrant", "pipelinesPurgePipeline", "pipelinesSetCredential",
		"pipelinesSetSecretRefs", "registryDeleteRepository", "reissueInvitation", "reissueOwnerInvitation",
		"rejectInstallationRoleReplica", "rejectPendingInstallationRoleReplicas", "rejectPendingRoleReplicas", "rejectRoleReplica",
		"removeIdentityConnection", "removeMember", "removeMemberIdentity", "removeMemberPasskey", "removeOperatorPasskey", "replaceIdentityConnectionCredentials", "resumeOrganization", "revokeInstallationRoleReplica",
		"revokeInstallationRoleServer", "revokeMemberSession", "revokeOperatorSession", "revokeRoleReplica", "revokeRoleServer",
		"revokeStation", "rotateRoleKey", "rotateStationKey", "setStationPoolInstalls", "setStationPoolServes", "setVariable", "setVariableLock", "suspendOrganization", "togglesSetProtectedState", "turnOffIdentityConnection", "turnOnIdentityConnection", "updateProjectSettings", "vaultChangeEntry", "vaultCreateEntry", "vaultRemoveEntry",
		"voidInstallationRoleJoinCode", "voidRoleJoinCode", "withdrawInvitation",
	}
	var got []string
	for _, op := range builtDocument(t).Operations() {
		if op.Safety == contract.SafetyDecision {
			got = append(got, op.ID)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the decisions are %v, want %v", got, want)
	}
}

// What widens who is given a secret needs a passkey of the last five minutes, as a deploy key does: making a grant, naming the refs a
// pipeline's secrets may be used on, and naming the credential that clones its repository. A change of any of these is a decision.
func TestWhatWidensWhoIsGivenASecretNeedsARecentPasskey(t *testing.T) {
	want := map[string]bool{"pipelinesCreateSecretGrant": true, "pipelinesSetSecretRefs": true, "pipelinesSetCredential": true}
	for _, op := range builtDocument(t).Operations() {
		if !want[op.ID] {
			continue
		}
		delete(want, op.ID)
		if op.StepUp != 300 || op.Safety != contract.SafetyDecision {
			t.Errorf("%s: step-up %d, safety %v, want 300 and a decision", op.ID, op.StepUp, op.Safety)
		}
	}
	if len(want) != 0 {
		t.Errorf("not in the contract: %v", want)
	}
}

// An agent is refused each decision of the built contract by the Authorizer the server is made with, whatever its role holds; a
// service account, a person and a Station with the same ask are not refused by it, and an agent is not refused anything else.
func TestAnAgentIsRefusedEveryDecisionOfTheBuiltContract(t *testing.T) {
	_, authz := wiring{authorizer: allowAll{}}.hooks(nil)
	asks := func(kind entry.ActorKind, op contract.Operation) error {
		return authz.Authorize(t.Context(), api.AuthzRequest{
			Principal:   api.Principal{ID: uuid.New(), Kind: kind, Via: entry.ViaToken, TokenRef: uuid.New()},
			OperationID: op.ID, Method: op.Method, Permission: op.Permission, Safety: op.Safety,
		})
	}
	decisions := 0
	for _, op := range builtDocument(t).Operations() {
		agent := asks(entry.ActorAgent, op)
		if op.Safety != contract.SafetyDecision {
			if agent != nil {
				t.Errorf("an agent asking for %s (%s): %v", op.ID, op.Safety, agent)
			}
			continue
		}
		decisions++
		if !errors.Is(agent, api.ErrDenied) {
			t.Errorf("an agent asking for the decision %s: %v", op.ID, agent)
		}
		for _, kind := range []entry.ActorKind{entry.ActorService, entry.ActorPerson, entry.ActorOperator, entry.ActorStation} {
			if err := asks(kind, op); err != nil {
				t.Errorf("%s asking for the decision %s: %v", kind, op.ID, err)
			}
		}
	}
	if decisions < 10 {
		t.Errorf("only %d decisions", decisions)
	}
}

// A GET that is no read is the claim of a Station, which takes work and raises a fence, and only that: it is a change that
// records, and no face may call it a read.
func TestOnlyTheClaimIsASafeMethodThatIsNotARead(t *testing.T) {
	var got []string
	for _, op := range builtDocument(t).Operations() {
		if op.Safe() && !op.Reads() {
			got = append(got, op.ID)
			if op.Safety != contract.SafetyChange {
				t.Errorf("%s is %s", op.ID, op.Safety)
			}
		}
	}
	if !slices.Equal(got, []string{"claimStationItems"}) {
		t.Errorf("the safe routes that are not reads: %v", got)
	}
}
