package sealing

import (
	"context"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/keyring"
)

// Column is a database column that holds a secret. Every column that does
// is listed in Registry: the migration seals it, the status counts it, and
// the tests hold the code that writes it to sealing it.
type Column struct {
	Table, Column string
	// Key is the column that identifies the row (the row's binding).
	Key string
	// BaseCol is the column that says which Organization owns the row ("" for a table that is not an Organization's):
	// the Organization is bound into what is sealed, so that a value cannot be moved to another Organization's row,
	// and the passes that walk the registry read it with the key (the same key may exist in two Organizations).
	BaseCol string
	// Where limits the rows (an SQL condition on this table), or "".
	Where   string
	Purpose string
	// Writers are the source files that write the column, relative to the
	// repository root; each must seal through this package (a test checks).
	Writers []string
	// Why says what the column holds.
	Why string

	// legacy decodes a value stored before sealing existed (nil: it was
	// stored as is).
	legacy func(ctx context.Context, s *Service, stored string) ([]byte, error)
}

func (c Column) binding(row string) keyring.Binding { return c.bindingIn("", row) }

// bindingIn is the binding of a row of an Organization: org is "" for the default Organization (so that everything
// sealed before Organizations existed still opens) and the Organization's id for any other.
func (c Column) bindingIn(org, row string) keyring.Binding {
	return keyring.Binding{Purpose: c.Purpose, Org: org, Table: c.Table, Column: c.Column, Row: row}
}

// inBase is the condition and argument that confine a query on the column's table to one Organization's rows ("" for
// a table that is not an Organization's: no condition).
func (c Column) inBase(base string) (string, []any) {
	if base == "" || c.BaseCol == "" {
		return "", nil
	}
	return " AND " + c.BaseCol + " = ?", []any{base}
}

// eachBase runs fn for the column once, or for a column of an Organization table once for each Organization (whatever its
// status), with handles that see only that Organization's rows. A database from before Organizations has one.
func (s *Service) eachBase(ctx context.Context, c Column, fn func(base string, db, kdb keyring.DB) error) error {
	if c.BaseCol == "" {
		return fn("", s.db, s.kdb)
	}
	ids, err := s.db.BaseIDs(ctx)
	if err != nil {
		return fn("", s.db, s.kdb)
	}
	for _, id := range ids {
		if err := s.db.InBase(ctx, id, func(q keyring.DB) error { return fn(id, q, lockedQ{q, s.db.WriteLock}) }); err != nil {
			return err
		}
	}
	return nil
}

// defaultBase is the id of the default Organization (store.DefaultBaseID); this package imports no store.
const defaultBase = "bs_default"

// orgOf is the org slot of a binding for the Organization a row's base_id names.
func orgOf(base string) string {
	if base == defaultBase {
		return ""
	}
	return base
}

func (c Column) legacyOpen(ctx context.Context, s *Service, stored string) ([]byte, error) {
	if c.legacy == nil {
		return []byte(stored), nil
	}
	return c.legacy(ctx, s, stored)
}

// legacySealer builds the sealer the previous releases used: AES-256-GCM
// under a key kept in the same database (shared value name).
func legacySealer(ctx context.Context, s *Service, name, purpose string) (*auth.Sealer, error) {
	k, ok, err := s.ReadShared(ctx, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("the old sealing key %q is gone, so values sealed with it cannot be read", name)
	}
	return auth.NewSealer(k, purpose)
}

var (
	metaColumn = Column{
		Table: "meta", Column: "value", Key: "key", Where: "key LIKE 'shared:%'", Purpose: keyring.PurposeTokens,
		Writers: []string{"internal/sealing/service.go", "internal/sealing/conn_tokens.go"},
		Why:     "the signing and sealing keys every server shares (login state, report links, Git run tokens), the shared runner token, and the tokens pasted into the setup guide for connections to other Git servers",
	}
	hostKeysColumn = Column{
		Table: "ssh_host_keys", Column: "sealed", Key: "algo", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/forge/sshkeys/hostkeys.go"},
		Why:     "the private host keys of the Git over SSH server",
		legacy: func(ctx context.Context, s *Service, stored string) ([]byte, error) {
			sl, err := legacySealer(ctx, s, "ssh_host_key_seal", "ssh-host-key")
			if err != nil {
				return nil, err
			}
			var der []byte
			if err := sl.Open(stored, &der); err != nil {
				return nil, err
			}
			return der, nil
		},
	}
	webhookURLColumn = Column{
		Table: "repo_webhooks", Column: "url", Key: "id", BaseCol: "base_id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/forge_hooks.go"},
		Why:     "the address a webhook delivers to: chat services' incoming webhooks carry their token in the path",
	}
	totpColumn = Column{
		Table: "local_accounts", Column: "totp_secret", Key: "username", BaseCol: "base_id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/identity.go"},
		Why:     "the authenticator (TOTP) secrets of built-in accounts: with one, a code can be made for that person",
	}
	eventSourcesColumn = Column{
		Table: "event_sources", Column: "secret_sealed", Key: "id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/engine/eventsources.go"},
		Why:     "the secrets that sign calls to a project's event sources",
	}
	eventSourceConfigColumn = Column{
		Table: "event_sources", Column: "config_sealed", Key: "id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/event_adapters.go"},
		Why:     "the credentials of the queue, stream or bucket that feeds an event source",
	}
	cmdbConnectionColumn = Column{
		Table: "cmdb_connection", Column: "config_sealed", Key: "base_id", BaseCol: "base_id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/inventory_connection.go"},
		Why:     "the credentials of the connection to a CMDB: with them the inventory and the change records of the organization could be read and changed",
	}
	outsideHooksColumn = Column{
		Table: "outside_hooks", Column: "secret_sealed", Key: "id", BaseCol: "base_id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/outside_hooks.go"},
		Why:     "the secrets with which outside Git hosts sign (or present) the deliveries of the webhooks Launchway made on them",
	}
	stateColumn = Column{
		Table: "tf_state_versions", Column: "sealed", Key: "id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/cac/tfstate/store.go"},
		Why:     "Terraform and OpenTofu state: it holds generated passwords, provider credentials and private keys in clear text by design of its format",
	}
	signingColumn = Column{
		Table: "signing_installation", Column: "sealed", Key: "id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/person_signing.go"},
		Why:     "the private signing key of the installation, with which Launchway signs the merge and suggestion commits it makes: with it, a commit could be made that looks like the product's",
	}
	webhooksColumn = Column{
		Table: "repo_webhooks", Column: "secret_sealed", Key: "id", BaseCol: "base_id", Purpose: keyring.PurposeSecrets,
		Writers: []string{"internal/store/forge_hooks.go"},
		Why:     "the secrets that sign webhook deliveries",
		legacy: func(ctx context.Context, s *Service, stored string) ([]byte, error) {
			sl, err := legacySealer(ctx, s, "webhook_secret_seal", "webhook-secret")
			if err != nil {
				return nil, err
			}
			var secret string
			if err := sl.Open(stored, &secret); err != nil {
				return nil, err
			}
			return []byte(secret), nil
		},
	}
)

// Registry lists every column that holds a secret, in the order the
// migration seals them: the values that were sealed with a key from the
// shared values come first, because that key is itself a shared value.
//
// New code that stores a secret in the database adds its column here, in the
// same change. TestSchemaSecretColumnsAreRegistered fails on a column whose
// name looks like it holds a secret and that is neither here nor explained in
// ExplainedColumns.
var Registry = []Column{webhooksColumn, webhookURLColumn, eventSourcesColumn, eventSourceConfigColumn, cmdbConnectionColumn, outsideHooksColumn, totpColumn, hostKeysColumn, metaColumn, stateColumn, signingColumn}

// ExplainedColumns lists columns whose names look like they hold a secret, and why
// they do not: a hash of a random value (a fast hash is right for 256 random
// bits), a public key, an identifier, or a reference to where a secret lives.
// TestSchemaSecretColumnsAreRegistered holds every column that looks
// secret to either this list or Registry.
var ExplainedColumns = func() map[string]string {
	out := make(map[string]string, len(explained))
	for _, e := range explained {
		out[e.column] = e.why
	}
	return out
}()

// explained is ExplainedColumns as written: a column and the reason.
var explained = []struct{ column, why string }{
	// Hashes of random values, or of public content: a fast hash is right for 256 random bits, and nothing can be recovered from it.
	{"audit.hash", "the SHA-256 of an audit entry and the previous hash (the tamper-evident chain): public content, nothing secret"},
	{"audit.prev_hash", "the previous audit entry's chain hash: public content, nothing secret"},
	{"run_archive.bundle_key", "the object-store key of a Flight's archive bundle (a path, not a credential)"},
	{"graph_nodes.key", "the natural key of a node (a repository path, a package name, an image name): an identifier"},
	{"graph_overrides.from_key", "a repository path: an identifier"},
	{"graph_overrides.to_key", "a repository path: an identifier"},
	{"sessions.id_hash", "SHA-256 of a 256-bit random session id"},
	{"api_tokens.hash", "SHA-256 of a 256-bit random token"},
	{"audit.token_id", "the id of the API token an audit log line was made with (the record naming it), never its value: an identifier"},
	{"audit.token_name", "the name a person gave the API token an audit log line was made with: a label, never its value"},
	{"work_agents.token_hash", "SHA-256 of a 160-bit random agent token"},
	{"work_agents.token_hint", "the last four characters of the agent's token, to tell tokens apart"},
	{"work_agents.token_at", "when the token was made"},
	{"work_proposals.group_key", "the name of a kind of finding that proposals are grouped under: an identifier"},
	{"work_proposals.dedupe_key", "the stable identifier of a finding: an identifier"},
	{"work_usage.tokens", "a count of model tokens an agent reported spending: a number, not a credential"},
	{"work_agents.budget_tokens_day", "a count of model tokens an agent may report spending: a number, not a credential"},
	{"work_agents.item_tokens", "a count of model tokens an agent may report spending on one item: a number, not a credential"},
	{"work_items.source_key", "the key an item had where it was imported from, or the proposal group that made it: an identifier"},
	{"runner_access_tokens.hash", "SHA-256 of a 256-bit random token"},
	{"runner_join_tokens.hash", "SHA-256 of a 256-bit random token"},
	{"deployments.pod_hash", "a digest of a pod template, not a credential"},
	{"runs.pipeline_hash", "a digest of the pipeline text"},
	{"webhook_deliveries.body_hash", "a digest of a received body, kept to detect repeats"},
	{"event_log.dedupe_key", "the value of a source's dedupe expression (a release id, an order number): an identifier chosen to tell events apart, never a credential; the events page says not to send secrets"},
	{"artifact_blobs.hash_state", "the state of a running digest of public content"},
	{"caches.hash_state", "the state of a running digest of cache content"},

	// References to where a secret lives, and public keys: never the secret.
	{"custom_step_uses.secrets", "the names of the secrets a custom step's manifest says it reads, comma-separated: names, never values"},
	{"forge_connections.cred_env", "the name of an environment variable"},
	{"forge_connections.cred_file", "a file path, or sealed:NAME, the name of a token kept sealed in meta"},
	{"repo_mirrors.cred_env", "the name of an environment variable"},
	{"repo_mirrors.cred_file", "a file path"},
	{"runner_identities.public_key", "a public key; the private half stays on the runner"},
	{"fleet_hosts.host_key", "a host's public key, pinned so a changed key is refused; the runner's private key is a secret reference"},
	{"runner_identities.join_token", "the join token's id, not the token (whose hash is runner_join_tokens.hash)"},
	{"findings.secret", "a flag saying a finding is a secret that was found; the secret itself is never stored"},

	// Built-in accounts: hashes, never the value.
	{"local_accounts.password_set_at", "a time"},
	{"local_accounts.password_hash", "an Argon2id hash of the password (salted, 64 MiB, 3 passes), never the password"},
	{"local_recovery_codes.code_hash", "an Argon2id hash of a single-use recovery code (salted), never the code"},
	{"local_links.token_hash", "SHA-256 of a 160-bit random one-time link token"},
	{"setup_state.code_hash", "SHA-256 of a 123-bit random one-time setup code"},

	// Names, identifiers and keys of rows, not secrets.
	{"blob_objects.key", "the object's name in the blob store"},
	{"artifact_blobs.store_key", "the object's name in the blob store"},
	{"release_assets.store_key", "the object's name in the blob store"},
	{"blob_uploads.key", "the object's name in the blob store"},
	{"caches.blob_key", "the object's name in the blob store"},
	{"registry_blobs.store_key", "the object's name in the blob store"},
	{"registry_upload_chunks.store_key", "the object's name in the blob store"},
	{"caches.key", "the cache's key as the pipeline names it"},
	{"repo_packs.blob_key", "the object's name in the blob store"},
	{"deployments.snapshot_key", "the name of a stored snapshot"},
	{"lane_holders.lane_key", "the name of a lane"},
	{"lane_waiting.lane_key", "the name of a lane"},
	{"runs.lane_key", "the name of a lane"},
	{"sbom_components.name_key", "a normalized component name"},
	{"schedule_fires.sched_key", "the name of a schedule"},
	{"schedule_seen.sched_key", "the name of a schedule"},
	{"step_inputs.origin_key", "where an input came from"},
	{"test_cases.test_key", "a test's identity"},
	{"test_stats.test_key", "a test's identity"},
	{"notifications.event_key", "the identity of the event a notification is about (run, kind), kept so that no message is sent twice; never a credential"},
	{"encryption_state.key", "the name of a fact (the table holds the installation id and migration progress, no key material)"},
	{"meta.key", "the name of a meta row"},
	{"toggles.key", "the toggle's name, as the code that reads it names it"},
	{"toggle_envs.key", "the toggle's name"},
	{"toggle_changes.key", "the toggle's name"},
	{"toggle_schedules.key", "the toggle's name"},
	{"toggle_evals.key", "the toggle's name, with a count of evaluations"},
	{"toggle_keys.secret_hash", "SHA-256 of a 256-bit random server SDK key; nothing can be recovered from it"},
	{"appcfg_keys.secret_hash", "SHA-256 of a 256-bit random application key that Launchway generated and showed once; nothing can be recovered from it"},
	{"appcfg_deliveries.hash", "a short SHA-256 fingerprint of the delivered settings' texts, which any Repository viewer can already read; secret-typed settings contribute only their reference; compared for drift, not a credential"},
	{"appcfg_deliveries.delivered_hash", "a copy of the delivery's fingerprint taken when it was delivered; not a credential"},
	{"appcfg_deliveries.observed_hash", "the fingerprint of the settings a runner reported seeing, checked against the report; not a credential"},

	// Counts.
	{"ai_explanations.input_tokens", "a count of model tokens"},
	{"ai_explanations.output_tokens", "a count of model tokens"},
	{"ai_usage.input_tokens", "a count of model tokens"},
	{"ai_usage.output_tokens", "a count of model tokens"},
}

// Box seals and opens one registered column's values, each bound to its row.
// With no root key it opens what the previous releases stored, and refuses to
// store anything new.
type Box struct {
	s *Service
	c Column
}

// HostKeys is the box of the SSH host keys (ssh_host_keys.sealed).
func (s *Service) HostKeys() *Box { return &Box{s, hostKeysColumn} }

// HookBox is the box of webhook secrets (repo_webhooks.secret_sealed), which
// also seals the hook's address (repo_webhooks.url, SealURL and OpenURL).
type HookBox struct {
	*Box
	urls *Box
}

// TOTP is the box of built-in accounts' authenticator secrets
// (local_accounts.totp_secret); the engine seals and opens through it.
func (s *Service) TOTP() *Box { return &Box{s, totpColumn} }

// Webhooks is the box of webhook secrets and addresses.
func (s *Service) Webhooks() *HookBox {
	return &HookBox{&Box{s, webhooksColumn}, &Box{s, webhookURLColumn}}
}

// SealURL seals a hook's address, bound to the hook.
func (b *HookBox) SealURL(ctx context.Context, row string, plain []byte) (string, error) {
	return b.urls.Seal(ctx, row, plain)
}

// SealURLIn is SealURL for a hook of an Organization (org as in a keyring Binding: "" is the default one).
func (b *HookBox) SealURLIn(ctx context.Context, org, row string, plain []byte) (string, error) {
	return b.urls.SealIn(ctx, org, row, plain)
}

// OpenURLIn is OpenURL for a hook of an Organization.
func (b *HookBox) OpenURLIn(ctx context.Context, org, row, stored string) ([]byte, error) {
	return b.urls.OpenIn(ctx, org, row, stored)
}

// OpenURL opens the stored address of a hook.
func (b *HookBox) OpenURL(ctx context.Context, row, stored string) ([]byte, error) {
	return b.urls.Open(ctx, row, stored)
}

// InstallationSigning is the box of the installation's signing key
// (signing_installation.sealed).
func (s *Service) InstallationSigning() *Box { return &Box{s, signingColumn} }

// EventSources is the box of event sources' signing secrets.
func (s *Service) EventSources() *Box { return &Box{s, eventSourcesColumn} }

// EventSourceConfigs is the box of the credentials that feed event sources (event_sources.config_sealed).
func (s *Service) EventSourceConfigs() *Box { return &Box{s, eventSourceConfigColumn} }

// OutsideHooks is the box of the secrets of webhooks made on outside Git hosts.
func (s *Service) OutsideHooks() *Box { return &Box{s, outsideHooksColumn} }

// CMDBConnection is the box of the credentials of a CMDB connection (cmdb_connection.config_sealed).
func (s *Service) CMDBConnection() *Box { return &Box{s, cmdbConnectionColumn} }

// Enabled says whether new values can be sealed.
func (b *Box) Enabled() bool { return b.s.Encrypted() }

// Seal seals plain for the row named by row (the value of the column's key).
func (b *Box) Seal(ctx context.Context, row string, plain []byte) (string, error) {
	return b.s.keys.Seal(ctx, b.c.binding(row), plain)
}

// SealIn is Seal for a row of an Organization (org as in a keyring Binding: "" is the default one).
func (b *Box) SealIn(ctx context.Context, org, row string, plain []byte) (string, error) {
	return b.s.keys.Seal(ctx, b.c.bindingIn(org, row), plain)
}

// Open opens a stored value of that row.
func (b *Box) Open(ctx context.Context, row, stored string) ([]byte, error) {
	return b.s.openStored(ctx, b.c, "", row, stored)
}

// OpenIn is Open for a row of an Organization.
func (b *Box) OpenIn(ctx context.Context, org, row, stored string) ([]byte, error) {
	return b.s.openStored(ctx, b.c, org, row, stored)
}

// SealRow is Seal for callers that have no context to give (the engine's
// account calls): it runs under one that is never cancelled, so that a request
// that gave up cannot leave a half-sealed account behind.
func (b *Box) SealRow(row string, plain []byte) (string, error) {
	return b.Seal(context.Background(), row, plain)
}

// OpenRow is Open under the same rule.
func (b *Box) OpenRow(row, stored string) ([]byte, error) {
	return b.Open(context.Background(), row, stored)
}

// SealRowIn is SealIn under the same rule as SealRow.
func (b *Box) SealRowIn(org, row string, plain []byte) (string, error) {
	return b.SealIn(context.Background(), org, row, plain)
}

// OpenRowIn is OpenIn under the same rule.
func (b *Box) OpenRowIn(org, row, stored string) ([]byte, error) {
	return b.OpenIn(context.Background(), org, row, stored)
}
