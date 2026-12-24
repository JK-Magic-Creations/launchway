---
title: "Data inventory"
level: reference
status: exists
question: "Which table and column holds what class of data, and how is it protected?"
---

# Data inventory

**Question.** Which table and column holds what class of data, and how is it protected?

**Up:** [Data classification](../architecture/classification/index.md)

This page is generated from the declarations in the migrations (`make data-inventory`), and the `generated` gate fails when it differs from what they say. Do not edit it: change the `COMMENT` in the migration, as [the classification](../internals/classification/checks.md) describes. Every table and column of the kernel and of every module is here, with what it holds and how it is protected.

## Summary

169 tables and 1742 columns.

| Class | Columns |
|---|---|
| secret | 23 |
| personal | 18 |
| customer-content | 14 |
| operational | 1681 |
| public | 6 |

## Tables

| Table | Class | What it is for |
|---|---|---|
| `delivery.defaults` | operational | the change setting, self-approval and emergency rollback defaults that every production-like environment of an Organization follows when it names none of its own |
| `delivery.environments` | operational | the environments of an Organization in promotion order, with their stage, change setting, protection and window |
| `delivery.freezes` | operational | the periods when no launch is allowed, for one environment or for all of them |
| `delivery.quota_locks` | operational | the row a creation locks before it counts against the limit of an Organization |
| `delivery.stages` | operational | the stages an Organization names, each with whether it is production-like |
| `devices.assignments` | operational | the versions of configuration profiles assigned to targets |
| `devices.device_facts` | operational | the facts reported about a device, each with its source and the time it was seen |
| `devices.device_identifiers` | operational | the identifiers of a device, unique in the Organization for each scheme |
| `devices.devices` | operational | the devices of an Organization, as assets with an enrollment state, an ownership and a control level |
| `devices.enrollment_history` | operational | the changes of enrollment state of a device, with who made each |
| `devices.profile_versions` | operational | the immutable versions of the configuration profiles of an Organization |
| `devices.profiles` | operational | the configuration profiles of an Organization, each a name for a series of immutable versions |
| `devices.targets` | operational | the targets of an Organization: names for the devices a rule over facts picks |
| `git.aliases` | operational | the old names that still lead to a renamed repository |
| `git.branch_pushes` | operational | who pushed each branch last, which an approval of a pull request is held against |
| `git.commit_intents` | operational | the commits made through the API that Git was asked for and that are not recorded yet, removed within minutes |
| `git.pull_checks` | operational | the last result of each pipeline and step that ran for a pull request, which the rules of a merge read |
| `git.pull_comments` | secret | the comments of the threads of a pull request |
| `git.pull_counters` | operational | the next pull request number of each repository |
| `git.pull_requests` | secret | the pull requests of a repository: a proposed change from one branch to another, and where it stands |
| `git.pull_reviewers` | operational | who was asked to review a pull request and has not done so since |
| `git.pull_reviews` | secret | the reviews of a pull request: what a reviewer said of one commit of it |
| `git.pull_revisions` | operational | the head and base of a pull request at each push, kept when a branch is force pushed |
| `git.pull_threads` | secret | the threads of comments of a pull request: what each is about, and whether it is resolved |
| `git.pull_viewed` | operational | which files of a pull request a person marked as viewed, and which change to each |
| `git.push_counters` | operational | the number of the last push of each Organization, which numbers the next one |
| `git.push_mirror_schedules` | operational | when the interval of each push mirror that has one is next due |
| `git.push_mirror_states` | operational | the state of the copying of each push mirror |
| `git.push_mirrors` | operational | the places outside this server that every push to a repository is copied to |
| `git.ref_rules` | operational | the rules of the refs of a repository and of the Organization, by pattern of full ref names |
| `git.repositories` | operational | the repositories of an Organization that the platform hosts |
| `git.repository_storage` | operational | repositories not yet made on disk by the platform Git server, removed once made |
| `git.servers` | operational | the Git servers that hold the data of the repositories of an Organization |
| `inventory.field_definitions` | operational | the custom fields an Organization defines for the records of a level |
| `inventory.field_values` | operational | the values of custom fields on Products and Projects, in the canonical text of their type |
| `inventory.identifier_schemes` | operational | the kinds of external identifier an Organization defines, such as the number another system gives a Project |
| `inventory.identifiers` | operational | the external identifiers of Products and Projects, one row each |
| `inventory.level_names` | operational | the names an Organization gives the levels of its inventory, in place of the defaults |
| `inventory.products` | operational | the Products of an Organization: the upper record of the inventory that Projects are grouped under |
| `inventory.project_facts` | operational | what the inventory says of a Project of the kernel: description, owner, support group, importance, Product and links |
| `inventory.project_tags` | operational | the tags of a Project, one row each |
| `inventory.search_terms` | operational | the words by which a Project is found, one row each |
| `inventory.stars` | operational | the Projects a member marked to find again: the own bookmark of a person |
| `kernel.access_feed` | operational | the sessions that ended, read by every server of the cell to drop them from memory |
| `kernel.audit_outbox` | operational | the audit events of the kernel global work, waiting to be read and cleared |
| `kernel.blob_candidates` | operational | objects to look at for collection |
| `kernel.blob_growing` | customer-content | objects being written in parts and readable while they grow |
| `kernel.blob_growing_parts` | customer-content | the parts of growing objects, in order |
| `kernel.blob_holds` | operational | the holds that keep objects, or the whole Organization, from being deleted |
| `kernel.blob_objects` | customer-content | the objects whose bytes are in a store: where they are, their sizes and checksums, and their life |
| `kernel.blob_parts` | operational | the parts of uploads in progress |
| `kernel.blob_placements` | operational | where each kind of content of an Organization is stored and the policy that applies to it |
| `kernel.blob_quota_changes` | operational | changes of the quota not yet folded into the totals |
| `kernel.blob_quota_slices` | operational | what each Organization may still store, split into slices |
| `kernel.blob_quota_totals` | operational | what each Organization uses and holds, and when the erasure of its bytes began |
| `kernel.blob_refs` | operational | which record of the Organization refers to which object |
| `kernel.blob_sessions` | customer-content | uploads in progress and the quota each holds |
| `kernel.cell_entries` | personal | the installation trail, one entry for each use of global work |
| `kernel.ceremonies` | secret | the passkey ceremonies under way, each a challenge used once |
| `kernel.delegation_uses` | operational | each decision that was made by a delegation, written with the decision |
| `kernel.delegations` | operational | the delegations of an Organization, each letting one API token make decisions in the name of the member who made it |
| `kernel.deploy_key_repositories` | operational | the repositories each deploy key may reach, by id |
| `kernel.deploy_keys` | operational | the SSH public keys of an Organization, by which a program reaches the repositories the key names over SSH |
| `kernel.directory_keys` | secret | the wrapped keys that seal the values of the identity part, which belong to no Organization |
| `kernel.external_identities` | personal | which account at a provider each member signs in with |
| `kernel.graph_edges` | operational | the spans of the edges of the software graph of each Organization: which thing related to which, how, from when to when, and who recorded it |
| `kernel.graph_evidence` | operational | what says that a node or an edge of the software graph is: which scope, at which file |
| `kernel.graph_nodes` | operational | the spans of the nodes of the software graph of each Organization: what thing was known, with which properties, from when to when, and who recorded it |
| `kernel.graph_scopes` | operational | what each source of the software graph says about one thing: the run it is at and the last it finished |
| `kernel.graph_subjects` | operational | how many pieces of evidence each node and edge of the software graph has |
| `kernel.graph_sweeps` | operational | how far the look at every Organization of the cell, made once for each change of build, has come |
| `kernel.host_codes` | secret | the one-time codes the host issues to make the first operator or to recover one |
| `kernel.idempotency_keys` | personal | the first answer to a request a caller named with a key, kept for a day so a retry gets it |
| `kernel.identity_ceremonies` | secret | the trips of browsers to a provider under way, each used once |
| `kernel.identity_connections` | secret | the OpenID Connect providers an Organization lets its members sign in through |
| `kernel.invitations` | secret | the invitations to become a member of an Organization |
| `kernel.job_count_changes` | operational | what each statement that changed jobs added to or took from the counts |
| `kernel.job_counts` | operational | how many jobs each Organization has in each state, folded from the changes |
| `kernel.job_orgs` | operational | the Organizations that have work, and whose turn it is |
| `kernel.job_schedules` | operational | the schedules of the whole cell and when each last fired |
| `kernel.job_servers` | operational | the servers of the cell that are alive |
| `kernel.job_singletons` | operational | the work that exactly one server of the cell does, and who holds it |
| `kernel.job_wakes` | operational | a note that an Organization has work or that a job at its limit ended |
| `kernel.jobs` | customer-content | background work: what is to run, for which Organization, and how it is going |
| `kernel.member_invitations` | secret | the invitations by which members bring other people into their Organization |
| `kernel.member_names` | personal | the name each member of an Organization goes by there, and went by for a while after they left |
| `kernel.members` | operational | the members of an Organization, each known to it by its own random id and role only |
| `kernel.memberships` | operational | which member of which Organization each person is, by random ids only |
| `kernel.module_settings` | operational | the value an operator gave one Organization for a setting of a module |
| `kernel.operator_passkeys` | operational | the passkeys of the operators, each a public key and its signature counter |
| `kernel.operators` | personal | the operators of the installation, who administer it and are in no Organization |
| `kernel.org_keys` | secret | the wrapped data keys and index keys of each Organization |
| `kernel.org_notices` | operational | the entries an Organization ledger must receive for changes made outside it, until they are delivered |
| `kernel.organization_create_keys` | personal | idempotency keys of requests that create an Organization, kept for a day |
| `kernel.organization_limits` | operational | a number for each named limit of an Organization |
| `kernel.organization_profiles` | customer-content | what an Organization says about itself, sealed under its own key |
| `kernel.organizations` | operational | the Organizations of the installation: the address, the state and the cell of each |
| `kernel.peer_keys` | secret | the wrapped keys by which the servers of one cell know one another |
| `kernel.people` | personal | the people who sign in to the Organizations of the installation |
| `kernel.person_ceremonies` | secret | the passkey ceremonies of people under way, each a challenge used once |
| `kernel.person_codes` | secret | the one-time codes the host issues to recover a person who lost every passkey |
| `kernel.person_feed` | operational | the sessions of people that ended and the rights that changed, read by every server of the cell to drop them from memory |
| `kernel.person_passkeys` | operational | the passkeys of the people, each a public key and its signature counter |
| `kernel.person_sessions` | secret | the sessions of the people, each bound to one Organization |
| `kernel.person_ssh_keys` | operational | the SSH public keys of the people, by which a person reaches Git over SSH |
| `kernel.project_aliases` | operational | the old paths of renamed or moved Projects, which still lead to them |
| `kernel.project_hook_marks` | operational | how far the hooks of each module on Projects have been told of the Projects an Organization already had |
| `kernel.project_settings` | operational | how deep the Organization lets its Projects nest, and whether its resources may be public |
| `kernel.projects` | operational | the folders of an Organization: where each is, by id and by path, and whether it is archived |
| `kernel.record_entries` | personal | the ledger of each Organization, one entry for each fact recorded in the transaction of the change |
| `kernel.record_private` | personal | the private fields of an entry, sealed, in a row that can be erased without the entry |
| `kernel.reserved_slugs` | operational | the words no Organization may take as its address |
| `kernel.resource_days` | operational | how many runs of each resource ended on each day and how many failed |
| `kernel.resource_reports` | operational | reports of runs of a resource that are not yet added into its sums |
| `kernel.resource_work` | operational | the newest run of each resource and whether its default branch is failing |
| `kernel.resources` | operational | which Project each resource of a module lives in, and who may read it beyond its grants |
| `kernel.role_join_codes` | secret | join code verifiers for replicas of one server |
| `kernel.role_old_key_uses` | operational | how often the key a replica left was used since, counted at most once a minute |
| `kernel.role_replicas` | operational | the replicas enrolled for each role server |
| `kernel.role_seen` | operational | when each replica of a role server was last seen |
| `kernel.role_servers` | operational | the role servers registered with this control plane, for the installation or for one Organization |
| `kernel.schema_migrations` | operational | the ledger of the migrations that have been applied, with a checksum of each file |
| `kernel.service_accounts` | operational | the service accounts and agents of an Organization, the principals that hold API tokens and are no members |
| `kernel.sessions` | secret | the sessions of the operators |
| `kernel.station_claim_assertions` | operational | the signed claims of Stations a server accepted, kept until they could no longer be accepted, to refuse one sent again |
| `kernel.station_items` | operational | the work queued for the Stations of an Organization and its claims |
| `kernel.station_join_codes` | secret | the one-time codes a Station joins a pool with |
| `kernel.station_objects` | operational | the stored objects a Station wrote for an item it held, by the item, the name the module declared and the fence |
| `kernel.station_pools` | operational | the pools an Organization keeps its Stations in |
| `kernel.station_seen` | operational | when each Station of an Organization was last seen |
| `kernel.stations` | operational | the Stations of an Organization and the public keys they sign their requests with |
| `kernel.storage_roots` | operational | the id of the root directory one holder of one kind keeps its data on, the database half of the marker in the root |
| `kernel.token_feed` | operational | the API tokens and holders whose tokens ended, read by every server of the cell to drop them from memory |
| `kernel.token_use` | personal | when each API token was last used, how often in the current hour, and from where |
| `kernel.tokens` | secret | the API tokens of an Organization, each held by a member or a service account |
| `kernel.variable_changes` | operational | the earlier values of variables, for the history of one |
| `kernel.variables` | operational | the values runs read by name, set on an Organization or a Project |
| `ping.echoes` | operational | the echoes an Organization asked the ping module for, without their messages |
| `ping.station_echoes` | operational | the echoes an Organization queued for the Stations of a pool, with how each ended |
| `pipelines.artifacts` | operational | the named sets of files a step attempt kept, each one stored object with the list of its files |
| `pipelines.definition_files` | operational | the definition files Stations read, each text kept once for a pipeline |
| `pipelines.definitions` | operational | the definitions Flights were planned from, each kept once |
| `pipelines.file_reads` | operational | the reads of a definition file that were asked for without a Flight, the newest of each pipeline |
| `pipelines.flight_counters` | operational | the number the next Flight of each pipeline takes |
| `pipelines.flight_inputs` | operational | the inputs of the Flights that have any |
| `pipelines.flight_pulls` | operational | the pull request each Flight of one is for |
| `pipelines.flights` | operational | the Flights of a pipeline: one run at a ref, its status and why it waits |
| `pipelines.grant_counts` | operational | how many grants each Organization holds against its limit |
| `pipelines.org_counts` | operational | how many pipelines each Organization holds against its limit |
| `pipelines.outputs` | operational | the files and directories a step attempt handed to the steps that need it, each one stored object |
| `pipelines.pipelines` | operational | the pipelines of an Organization: where each one reads its definition from |
| `pipelines.push_skips` | operational | the pushes that started no Flight of a pipeline, one row for each, so that the skip is recorded once however often the job is delivered |
| `pipelines.secret_grants` | operational | the secret references a pipeline may use, as an administrator granted them, each to a repository or a pipeline |
| `pipelines.split_times` | operational | how long the items of a divided step take |
| `pipelines.step_attempts` | operational | the tries of the steps of a Flight, each with its status and how it ended |
| `pipelines.step_splits` | operational | which part of a divided step got which items in a Flight |
| `pipelines.test_failures` | secret | the tests of the step attempts that did not simply pass |
| `pipelines.test_reports` | operational | how the tests of a step attempt ended, by the result files the step wrote |
| `registry.contents` | operational | the objects of blob storage the registry holds, and the uploads under way |
| `registry.links` | customer-content | the blobs of each repository, by digest |
| `registry.manifest_needs` | operational | what each manifest names |
| `registry.manifests` | customer-content | the manifests of each repository |
| `registry.repositories` | operational | the image repositories of an Organization |
| `registry.tags` | operational | the tags of each repository |
| `toggles.quota_locks` | operational | the row a creation locks before it counts against the limit of an Organization |
| `toggles.removed_keys` | operational | the keys of the toggles that were removed, so that making one again is a protected change |
| `toggles.states` | operational | the state of a toggle in an environment: on or off, its prerequisites, its rules and what it serves otherwise. It holds personal data in the clear (the values of rules: user ids, email addresses) until a module can hold a sealed column |
| `toggles.toggles` | operational | the feature toggles of an Organization: key, type, kind, salt and the safe value of a kill switch |
| `vault.entries` | operational | the named secrets of an Organization: where each value is kept and what it is for, never the value |

## Columns

| Table | Column | Class | Protection | Purpose | Retention | Note |
|---|---|---|---|---|---|---|
| `delivery.defaults` | `org_id` | operational | clear | - | - | - |
| `delivery.defaults` | `id` | operational | clear | - | - | - |
| `delivery.defaults` | `change_mode` | operational | clear | - | - | record or required |
| `delivery.defaults` | `self_approval` | operational | clear | - | - | deny or allow |
| `delivery.defaults` | `emergency_rollback` | operational | clear | - | - | allow or require_approval |
| `delivery.defaults` | `version` | operational | clear | - | - | - |
| `delivery.defaults` | `updated_at` | operational | clear | - | - | - |
| `delivery.environments` | `org_id` | operational | clear | - | - | - |
| `delivery.environments` | `id` | operational | clear | - | - | - |
| `delivery.environments` | `name` | operational | clear | - | - | a slug of the Organization: letters, digits, dot, dash and underscore |
| `delivery.environments` | `name_key` | operational | clear | - | - | the name in lower case, as bytes |
| `delivery.environments` | `description` | operational | clear | - | - | - |
| `delivery.environments` | `stage` | operational | clear | - | - | the key of a stage of the Organization or a built-in one |
| `delivery.environments` | `is_stage_guessed` | operational | clear | - | - | the stage was read from the name and no person has confirmed it |
| `delivery.environments` | `place` | operational | clear | - | - | the place in the order a change is promoted through |
| `delivery.environments` | `change_mode` | operational | clear | - | - | none, record or required, and empty follows the stage |
| `delivery.environments` | `protection` | operational | clear | - | - | the word tier follows the stage of the environment, protected and open say so |
| `delivery.environments` | `min_approvals` | operational | clear | - | - | the fewest different people who must approve a launch here when it is protected |
| `delivery.environments` | `self_approval` | operational | clear | - | - | inherit, allow or deny: whether the person who asked may approve their own launch |
| `delivery.environments` | `emergency_rollback` | operational | clear | - | - | inherit, allow or require_approval |
| `delivery.environments` | `window_spec` | operational | clear | - | - | when launches are allowed: days, from, to, zone and what happens outside |
| `delivery.environments` | `is_archived` | operational | clear | - | - | - |
| `delivery.environments` | `version` | operational | clear | - | - | - |
| `delivery.environments` | `created_at` | operational | clear | - | - | - |
| `delivery.environments` | `updated_at` | operational | clear | - | - | - |
| `delivery.freezes` | `org_id` | operational | clear | - | - | - |
| `delivery.freezes` | `id` | operational | clear | - | - | - |
| `delivery.freezes` | `environment_id` | operational | clear | - | - | null freezes every environment of the Organization |
| `delivery.freezes` | `environment_name` | operational | clear | - | - | the name of the environment when the freeze was set and empty for a freeze of every environment |
| `delivery.freezes` | `environment_deleted_at` | operational | clear | - | - | when the environment was removed for good, empty while it exists, and the freeze holds nothing from then on |
| `delivery.freezes` | `reason` | operational | clear | - | - | why, in a sentence |
| `delivery.freezes` | `starts_at` | operational | clear | - | - | - |
| `delivery.freezes` | `ends_at` | operational | clear | - | - | - |
| `delivery.freezes` | `lifted_at` | operational | clear | - | - | when the freeze was lifted before its end, empty otherwise |
| `delivery.freezes` | `created_at` | operational | clear | - | - | - |
| `delivery.quota_locks` | `org_id` | operational | clear | - | - | - |
| `delivery.quota_locks` | `id` | operational | clear | - | - | - |
| `delivery.quota_locks` | `kind` | operational | clear | - | - | - |
| `delivery.stages` | `org_id` | operational | clear | - | - | - |
| `delivery.stages` | `id` | operational | clear | - | - | - |
| `delivery.stages` | `key` | operational | clear | - | - | lower-case letters, digits, dash and underscore |
| `delivery.stages` | `label` | operational | clear | - | - | the name shown to people |
| `delivery.stages` | `is_production_like` | operational | clear | - | - | whether the rules that guard production apply to environments of the stage |
| `delivery.stages` | `version` | operational | clear | - | - | - |
| `delivery.stages` | `created_at` | operational | clear | - | - | - |
| `delivery.stages` | `updated_at` | operational | clear | - | - | - |
| `devices.assignments` | `org_id` | operational | clear | - | - | - |
| `devices.assignments` | `id` | operational | clear | - | - | - |
| `devices.assignments` | `target_id` | operational | clear | - | - | - |
| `devices.assignments` | `profile_id` | operational | clear | - | - | - |
| `devices.assignments` | `profile_version_id` | operational | clear | - | - | the version of the profile the target is to have |
| `devices.assignments` | `state` | operational | clear | - | - | - |
| `devices.assignments` | `version` | operational | clear | - | - | - |
| `devices.assignments` | `retired_at` | operational | clear | - | - | - |
| `devices.assignments` | `created_at` | operational | clear | - | - | - |
| `devices.assignments` | `updated_at` | operational | clear | - | - | - |
| `devices.device_facts` | `org_id` | operational | clear | - | - | - |
| `devices.device_facts` | `id` | operational | clear | - | - | - |
| `devices.device_facts` | `device_id` | operational | clear | - | - | - |
| `devices.device_facts` | `name` | operational | clear | - | - | a dotted lower-case name such as os.version |
| `devices.device_facts` | `source` | operational | clear | - | - | who reported the fact: agent, a protocol, manual or import |
| `devices.device_facts` | `value` | operational | clear | - | - | a JSON value of at most 4096 bytes, and the module refuses the names its control level may not collect |
| `devices.device_facts` | `seen_at` | operational | clear | - | - | the time the source saw the value, not the time it was recorded |
| `devices.device_facts` | `recorded_at` | operational | clear | - | - | - |
| `devices.device_identifiers` | `org_id` | operational | clear | - | - | - |
| `devices.device_identifiers` | `id` | operational | clear | - | - | - |
| `devices.device_identifiers` | `device_id` | operational | clear | - | - | - |
| `devices.device_identifiers` | `scheme` | operational | clear | - | - | serial, hardware-uuid, imei, agent and the like, a lower-case word |
| `devices.device_identifiers` | `value` | operational | clear | - | - | the identifier as the scheme writes it, normalized by the module, in the clear only until the module can seal what it keeps because a serial number can name its holder |
| `devices.device_identifiers` | `created_at` | operational | clear | - | - | - |
| `devices.devices` | `org_id` | operational | clear | - | - | - |
| `devices.devices` | `id` | operational | clear | - | - | the id of the asset, which never changes and is the id of the device in the software graph |
| `devices.devices` | `name` | operational | clear | - | - | a label an administrator gives, with no secret and no name of a person in it until the module can seal what it keeps |
| `devices.devices` | `platform` | operational | clear | - | - | the operating system family, a lower-case word |
| `devices.devices` | `form` | operational | clear | - | - | phone, tablet, laptop or desktop, a lower-case word |
| `devices.devices` | `ownership` | operational | clear | - | - | organization, personal or shared |
| `devices.devices` | `control_level` | operational | clear | - | - | what may be managed and seen: agent, supervised, work-profile or inventory-only |
| `devices.devices` | `holder_id` | operational | clear | - | - | the id of the member who holds the device, no name |
| `devices.devices` | `site` | operational | clear | - | - | a label of the place where the device is kept |
| `devices.devices` | `state` | operational | clear | - | - | the enrollment state |
| `devices.devices` | `state_changed_at` | operational | clear | - | - | - |
| `devices.devices` | `last_reported_at` | operational | clear | - | - | the latest time a fact of the device was seen, from any source |
| `devices.devices` | `version` | operational | clear | - | - | - |
| `devices.devices` | `created_at` | operational | clear | - | - | - |
| `devices.devices` | `updated_at` | operational | clear | - | - | - |
| `devices.enrollment_history` | `org_id` | operational | clear | - | - | - |
| `devices.enrollment_history` | `id` | operational | clear | - | - | - |
| `devices.enrollment_history` | `device_id` | operational | clear | - | - | - |
| `devices.enrollment_history` | `from_state` | operational | clear | - | - | empty for the first row of a device |
| `devices.enrollment_history` | `to_state` | operational | clear | - | - | - |
| `devices.enrollment_history` | `channel` | operational | clear | - | - | agent or the protocol the change came through, where there is one |
| `devices.enrollment_history` | `reason` | operational | clear | - | - | why, in words, required for a loss and a retirement |
| `devices.enrollment_history` | `actor_kind` | operational | clear | - | - | the kind of actor that made the change, as the ledger names it |
| `devices.enrollment_history` | `actor_id` | operational | clear | - | - | the id of the actor |
| `devices.enrollment_history` | `created_at` | operational | clear | - | - | - |
| `devices.profile_versions` | `org_id` | operational | clear | - | - | - |
| `devices.profile_versions` | `id` | operational | clear | - | - | - |
| `devices.profile_versions` | `profile_id` | operational | clear | - | - | - |
| `devices.profile_versions` | `number` | operational | clear | - | - | - |
| `devices.profile_versions` | `content` | operational | clear | - | - | the settings, required apps and update rules as a JSON object, kept as the text the checksum is of (keys in order, no space, each number as written) and shown as it is, at most 65536 bytes, with no secret in it: a setting that needs one names it by reference |
| `devices.profile_versions` | `content_sha256` | operational | clear | - | - | the SHA-256 of the content, in hexadecimal |
| `devices.profile_versions` | `origin` | operational | clear | - | - | platform for a version written in the product, repository for one read from a repository |
| `devices.profile_versions` | `origin_ref` | operational | clear | - | - | where in the repository the version was read, such as a commit and a path |
| `devices.profile_versions` | `note` | operational | clear | - | - | why the version was made, in words |
| `devices.profile_versions` | `retired_at` | operational | clear | - | - | when the version stopped being assignable |
| `devices.profile_versions` | `created_at` | operational | clear | - | - | - |
| `devices.profiles` | `org_id` | operational | clear | - | - | - |
| `devices.profiles` | `id` | operational | clear | - | - | - |
| `devices.profiles` | `name` | operational | clear | - | - | - |
| `devices.profiles` | `name_key` | operational | clear | - | - | the name in lower case, as bytes |
| `devices.profiles` | `description` | operational | clear | - | - | - |
| `devices.profiles` | `platform` | operational | clear | - | - | the platform the profile is for, or any |
| `devices.profiles` | `state` | operational | clear | - | - | - |
| `devices.profiles` | `latest_number` | operational | clear | - | - | the number of the newest version, zero before the first |
| `devices.profiles` | `version` | operational | clear | - | - | - |
| `devices.profiles` | `retired_at` | operational | clear | - | - | - |
| `devices.profiles` | `created_at` | operational | clear | - | - | - |
| `devices.profiles` | `updated_at` | operational | clear | - | - | - |
| `devices.targets` | `org_id` | operational | clear | - | - | - |
| `devices.targets` | `id` | operational | clear | - | - | - |
| `devices.targets` | `name` | operational | clear | - | - | - |
| `devices.targets` | `name_key` | operational | clear | - | - | the name in lower case, as bytes |
| `devices.targets` | `description` | operational | clear | - | - | - |
| `devices.targets` | `expression` | operational | clear | - | - | the rule over facts, as written, not checked or evaluated yet |
| `devices.targets` | `state` | operational | clear | - | - | - |
| `devices.targets` | `version` | operational | clear | - | - | - |
| `devices.targets` | `retired_at` | operational | clear | - | - | - |
| `devices.targets` | `created_at` | operational | clear | - | - | - |
| `devices.targets` | `updated_at` | operational | clear | - | - | - |
| `git.aliases` | `org_id` | operational | clear | - | - | - |
| `git.aliases` | `id` | operational | clear | - | - | - |
| `git.aliases` | `repository_id` | operational | clear | - | - | - |
| `git.aliases` | `name_key` | operational | clear | - | - | an old name of the repository in lower case, as bytes |
| `git.aliases` | `created_at` | operational | clear | - | - | - |
| `git.branch_pushes` | `org_id` | operational | clear | - | - | - |
| `git.branch_pushes` | `id` | operational | clear | - | - | - |
| `git.branch_pushes` | `repository_id` | operational | clear | - | - | - |
| `git.branch_pushes` | `branch` | operational | clear | - | - | a branch name, as in the Git ref |
| `git.branch_pushes` | `commit` | operational | clear | - | - | the commit the push left the branch at, a row says nothing of any other |
| `git.branch_pushes` | `actor_kind` | operational | clear | - | - | - |
| `git.branch_pushes` | `actor` | operational | clear | - | - | the id of the principal that pushed, never a name |
| `git.branch_pushes` | `pushed_at` | operational | clear | - | - | - |
| `git.commit_intents` | `org_id` | operational | clear | - | - | - |
| `git.commit_intents` | `id` | operational | clear | - | - | the id of the push the commit is recorded as |
| `git.commit_intents` | `repository_id` | operational | clear | - | - | - |
| `git.commit_intents` | `branch` | operational | clear | - | - | the branch the commit goes to, without refs/heads/ |
| `git.commit_intents` | `old_commit` | operational | clear | - | - | where the branch was, zeros for a new branch |
| `git.commit_intents` | `new_commit` | operational | clear | - | - | - |
| `git.commit_intents` | `way` | operational | clear | - | - | how the request came in: session, token or mcp |
| `git.commit_intents` | `actor_kind` | operational | clear | - | - | - |
| `git.commit_intents` | `actor` | operational | clear | - | - | the id of the principal that made the commit, never a name |
| `git.commit_intents` | `bypassed` | operational | clear | - | - | the rules of the refs the principal bypassed, by id, kind, pattern and the reason they may |
| `git.commit_intents` | `is_pull_asked` | operational | clear | - | - | a pull request was asked for with the commit |
| `git.commit_intents` | `created_at` | operational | clear | - | - | - |
| `git.commit_intents` | `recorded_at` | operational | clear | - | - | when the commit was recorded, empty until then |
| `git.commit_intents` | `pull_request_id` | operational | clear | - | - | the pull request the commit merges, empty for a commit of files |
| `git.commit_intents` | `merge_method` | operational | clear | - | - | merge, squash or rebase |
| `git.commit_intents` | `merge_head` | operational | clear | - | - | the commit of the source that is merged |
| `git.commit_intents` | `drop_branch` | operational | clear | - | - | the source branch when the same move removes it, empty when it stays |
| `git.pull_checks` | `org_id` | operational | clear | - | - | - |
| `git.pull_checks` | `id` | operational | clear | - | - | - |
| `git.pull_checks` | `repository_id` | operational | clear | - | - | - |
| `git.pull_checks` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_checks` | `source_id` | operational | clear | - | - | the id of the pipeline that ran |
| `git.pull_checks` | `name` | operational | clear | - | - | the name of the pipeline when it reported |
| `git.pull_checks` | `step` | operational | clear | - | - | the step the result is of, empty for the pipeline as a whole |
| `git.pull_checks` | `is_proposed` | operational | clear | - | - | the pipeline file of the change was run and not the one of the target, which no rule rests on |
| `git.pull_checks` | `head` | operational | clear | - | - | the commit of the change that was tested |
| `git.pull_checks` | `base` | operational | clear | - | - | the commit of the target it was merged with, an older one than the target is at now makes the result old |
| `git.pull_checks` | `test_number` | operational | clear | - | - | which merge to test the run is of, an earlier one never replaces a later one |
| `git.pull_checks` | `flight` | operational | clear | - | - | the id of the run |
| `git.pull_checks` | `run` | operational | clear | - | - | the number of the run, an earlier run of the same merge never replaces a later one |
| `git.pull_checks` | `state` | operational | clear | - | - | - |
| `git.pull_checks` | `reason` | operational | clear | - | - | a sentence or a code of the platform for why it ended so, no text of a customer |
| `git.pull_checks` | `started_at` | operational | clear | - | - | - |
| `git.pull_checks` | `ended_at` | operational | clear | - | - | - |
| `git.pull_checks` | `updated_at` | operational | clear | - | - | - |
| `git.pull_comments` | `org_id` | operational | clear | - | - | - |
| `git.pull_comments` | `id` | operational | clear | - | - | - |
| `git.pull_comments` | `repository_id` | operational | clear | - | - | - |
| `git.pull_comments` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_comments` | `thread_id` | operational | clear | - | - | - |
| `git.pull_comments` | `review_id` | operational | clear | - | - | the review it was sent with, if any |
| `git.pull_comments` | `seq` | operational | clear | - | - | the number of the comment in its thread |
| `git.pull_comments` | `body_sealed` | secret | sealed | what the commenter wrote | `row-lifetime` | Markdown, removed when the comment is deleted |
| `git.pull_comments` | `actor_kind` | operational | clear | - | - | the kind of actor that wrote it, so a comment of an agent is marked (GIT-30) |
| `git.pull_comments` | `actor` | operational | clear | - | - | the id of the principal that wrote it, never a name |
| `git.pull_comments` | `on_behalf_of` | operational | clear | - | - | the id of the person an agent acted for |
| `git.pull_comments` | `created_at` | operational | clear | - | - | - |
| `git.pull_comments` | `edited_at` | operational | clear | - | - | - |
| `git.pull_comments` | `deleted_at` | operational | clear | - | - | - |
| `git.pull_counters` | `org_id` | operational | clear | - | - | - |
| `git.pull_counters` | `id` | operational | clear | - | - | - |
| `git.pull_counters` | `repository_id` | operational | clear | - | - | - |
| `git.pull_counters` | `next_number` | operational | clear | - | - | - |
| `git.pull_requests` | `org_id` | operational | clear | - | - | - |
| `git.pull_requests` | `id` | operational | clear | - | - | - |
| `git.pull_requests` | `repository_id` | operational | clear | - | - | - |
| `git.pull_requests` | `number` | operational | clear | - | - | the number in the repository, which people name a pull request by |
| `git.pull_requests` | `state` | operational | clear | - | - | open, queued, merged or closed, a draft is a mark on an open one |
| `git.pull_requests` | `is_draft` | operational | clear | - | - | - |
| `git.pull_requests` | `title` | operational | clear | - | - | a label for people to read, as a repository name is, kept in the clear so a list can be found by it, no secret |
| `git.pull_requests` | `body_sealed` | secret | sealed | the description the author wrote | `row-lifetime` | a customer wrote it, so it is held as the strictest class a module may seal into, Markdown, sealed under the Organization key with the row id as the row |
| `git.pull_requests` | `source_branch` | operational | clear | - | - | a branch name, as in the Git ref |
| `git.pull_requests` | `target_branch` | operational | clear | - | - | a branch name, as in the Git ref |
| `git.pull_requests` | `head` | operational | clear | - | - | the commit at the tip of the source branch at the latest revision |
| `git.pull_requests` | `base` | operational | clear | - | - | the commit at the tip of the target branch at the latest revision |
| `git.pull_requests` | `merge_base` | operational | clear | - | - | - |
| `git.pull_requests` | `merge_commit` | operational | clear | - | - | the commit a merge made, empty until merged |
| `git.pull_requests` | `merge_method` | operational | clear | - | - | - |
| `git.pull_requests` | `merged_by` | operational | clear | - | - | the id of the principal that merged, never a name |
| `git.pull_requests` | `closed_by` | operational | clear | - | - | the id of the principal that closed, never a name |
| `git.pull_requests` | `author_actor_kind` | operational | clear | - | - | the kind of actor that opened it, so a pull request an agent wrote is marked (GIT-30) |
| `git.pull_requests` | `author_principal` | operational | clear | - | - | the id of the principal that opened it, never a name |
| `git.pull_requests` | `author_on_behalf_of` | operational | clear | - | - | the id of the person an agent acted for, whose approval then does not count |
| `git.pull_requests` | `reverts_number` | operational | clear | - | - | the number of the pull request this one reverts, 0 for none |
| `git.pull_requests` | `revision_count` | operational | clear | - | - | - |
| `git.pull_requests` | `source_push_order` | operational | clear | - | - | the number of the last push that named the source branch and that the pull request has followed, or the last number issued when it was made or reopened, so a push with a smaller or equal number is ignored |
| `git.pull_requests` | `target_push_order` | operational | clear | - | - | the same for the target branch |
| `git.pull_requests` | `version` | operational | clear | - | - | counts the changes, for the etag |
| `git.pull_requests` | `created_at` | operational | clear | - | - | - |
| `git.pull_requests` | `updated_at` | operational | clear | - | - | - |
| `git.pull_requests` | `merged_at` | operational | clear | - | - | - |
| `git.pull_requests` | `closed_at` | operational | clear | - | - | - |
| `git.pull_requests` | `test_count` | operational | clear | - | - | how many times the change was merged with its target to be tested, which orders its runs, empty for none |
| `git.pull_reviewers` | `org_id` | operational | clear | - | - | - |
| `git.pull_reviewers` | `id` | operational | clear | - | - | - |
| `git.pull_reviewers` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_reviewers` | `reviewer` | operational | clear | - | - | the member id of the one who was asked, never a name |
| `git.pull_reviewers` | `asked_by` | operational | clear | - | - | the id of the principal that asked, never a name |
| `git.pull_reviewers` | `asked_at` | operational | clear | - | - | - |
| `git.pull_reviews` | `org_id` | operational | clear | - | - | - |
| `git.pull_reviews` | `id` | operational | clear | - | - | - |
| `git.pull_reviews` | `repository_id` | operational | clear | - | - | - |
| `git.pull_reviews` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_reviews` | `seq` | operational | clear | - | - | the number of the review in its pull request, which orders what a reviewer said |
| `git.pull_reviews` | `revision` | operational | clear | - | - | the revision that was reviewed |
| `git.pull_reviews` | `head` | operational | clear | - | - | the commit that was reviewed, an approval is bound to it |
| `git.pull_reviews` | `target_branch` | operational | clear | - | - | the branch the change was to go to when it was reviewed, whose rules the reviewer had before them |
| `git.pull_reviews` | `verdict` | operational | clear | - | - | - |
| `git.pull_reviews` | `body_sealed` | secret | sealed | what the reviewer wrote | `row-lifetime` | Markdown, sealed under the Organization key with the row id as the row |
| `git.pull_reviews` | `actor_kind` | operational | clear | - | - | the kind of actor that gave it, so a review of an agent is marked (GIT-30) |
| `git.pull_reviews` | `actor` | operational | clear | - | - | the id of the principal that gave it, never a name |
| `git.pull_reviews` | `on_behalf_of` | operational | clear | - | - | the id of the person an agent acted for |
| `git.pull_reviews` | `created_at` | operational | clear | - | - | - |
| `git.pull_reviews` | `dismissed_at` | operational | clear | - | - | when it was dismissed, a dismissed review counts for nothing |
| `git.pull_reviews` | `dismissed_by` | operational | clear | - | - | the id of the principal that dismissed it, never a name |
| `git.pull_reviews` | `dismissed_reason_sealed` | secret | sealed | why the review was dismissed | `row-lifetime` | a person wrote it |
| `git.pull_revisions` | `org_id` | operational | clear | - | - | - |
| `git.pull_revisions` | `id` | operational | clear | - | - | - |
| `git.pull_revisions` | `repository_id` | operational | clear | - | - | - |
| `git.pull_revisions` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_revisions` | `seq` | operational | clear | - | - | - |
| `git.pull_revisions` | `head` | operational | clear | - | - | - |
| `git.pull_revisions` | `base` | operational | clear | - | - | - |
| `git.pull_revisions` | `is_forced` | operational | clear | - | - | the new head did not contain the old one, only true once it was read and never guessed |
| `git.pull_revisions` | `is_pending` | operational | clear | - | - | the push is recorded, whether it rewrote history and the merge base are not yet read from the repository, a job does that |
| `git.pull_revisions` | `is_unknown` | operational | clear | - | - | the job found that the commits of the revision are no longer in the repository (a later push replaced them), so whether it rewrote history can never be read, and it is not marked as rewritten |
| `git.pull_revisions` | `is_unread` | operational | clear | - | - | the revision was tried as many times as a revision is and its own read could not be made (too large, or longer than a read may take): it is no longer pending, and a reopening or the next push to the pull request gives it a fresh attempt |
| `git.pull_revisions` | `unread_reason` | operational | clear | - | - | why an unread revision could not be read, a short word (too_large, too_slow, git_failed or unavailable), empty while it is not unread |
| `git.pull_revisions` | `pushed_side` | operational | clear | - | - | which branch of the pull request the push moved, source or target, while the facts are pending |
| `git.pull_revisions` | `settle_attempts` | operational | clear | - | - | how many times the read of the revision failed for a cause that is the revision own (an answer too large, a read that took longer than a read may): the only cause that counts toward the cap, never a role that was not ready or busy, a transport error or a run that ran out of its time |
| `git.pull_revisions` | `settle_deferrals` | operational | clear | - | - | how many times the read was put off for a cause that is not the revision own, which makes the wait before the next try grow |
| `git.pull_revisions` | `settle_retry_at` | operational | clear | - | - | no job takes the revision before this time (the wait after a read that was put off or that failed) |
| `git.pull_revisions` | `settle_claimed_at` | operational | clear | - | - | when a job took the revision to read its facts, which is also the name of that claim: only the job that holds it releases or settles the revision, and another job leaves it alone until a lease has passed |
| `git.pull_revisions` | `settle_deferred_at` | operational | clear | - | - | when the read of the revision was first put off for a cause that is not its own, which a day later ends the waiting: the revision is then unread, with the reason unavailable |
| `git.pull_revisions` | `actor_kind` | operational | clear | - | - | - |
| `git.pull_revisions` | `actor` | operational | clear | - | - | the id of the principal that pushed, never a name |
| `git.pull_revisions` | `created_at` | operational | clear | - | - | - |
| `git.pull_revisions` | `pusher_kind` | operational | clear | - | - | what the pusher is, empty when the actor pushed or it is not known who did |
| `git.pull_revisions` | `pusher` | operational | clear | - | - | the id of the principal that pushed the head before the actor opened or reopened the pull request, never a name |
| `git.pull_threads` | `org_id` | operational | clear | - | - | - |
| `git.pull_threads` | `id` | operational | clear | - | - | - |
| `git.pull_threads` | `repository_id` | operational | clear | - | - | - |
| `git.pull_threads` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_threads` | `seq` | operational | clear | - | - | the number of the thread in its pull request |
| `git.pull_threads` | `revision` | operational | clear | - | - | the revision the thread was started at |
| `git.pull_threads` | `at_commit` | operational | clear | - | - | the commit whose file the lines are numbered in |
| `git.pull_threads` | `path` | operational | clear | - | - | the path of a file, as in the Git tree, empty for a thread about the whole pull request |
| `git.pull_threads` | `side` | operational | clear | - | - | the file as the source branch has it or as it was at the merge base |
| `git.pull_threads` | `start_line` | operational | clear | - | - | zero for the whole file |
| `git.pull_threads` | `line` | operational | clear | - | - | zero for the whole file |
| `git.pull_threads` | `lines_sealed` | secret | sealed | the lines the thread is about, shown when the code has moved on | `row-lifetime` | code of a repository |
| `git.pull_threads` | `seen_commit` | operational | clear | - | - | the commit the thread was last found in |
| `git.pull_threads` | `seen_start_line` | operational | clear | - | - | - |
| `git.pull_threads` | `seen_line` | operational | clear | - | - | - |
| `git.pull_threads` | `is_outdated` | operational | clear | - | - | the lines were changed or are gone |
| `git.pull_threads` | `comment_count` | operational | clear | - | - | how many comments it was given, which numbers the next |
| `git.pull_threads` | `resolved_at` | operational | clear | - | - | - |
| `git.pull_threads` | `resolved_by` | operational | clear | - | - | the id of the principal that resolved it, never a name |
| `git.pull_threads` | `created_at` | operational | clear | - | - | - |
| `git.pull_viewed` | `org_id` | operational | clear | - | - | - |
| `git.pull_viewed` | `id` | operational | clear | - | - | - |
| `git.pull_viewed` | `repository_id` | operational | clear | - | - | - |
| `git.pull_viewed` | `pull_request_id` | operational | clear | - | - | - |
| `git.pull_viewed` | `person` | operational | clear | - | - | the id of the person whose mark it is, never a name |
| `git.pull_viewed` | `path` | operational | clear | - | - | the path of a file, as in the Git tree |
| `git.pull_viewed` | `change` | operational | clear | - | - | the id of the change to the file that was viewed, the same as long as its two versions are |
| `git.pull_viewed` | `viewed_at` | operational | clear | - | - | - |
| `git.push_counters` | `org_id` | operational | clear | - | - | - |
| `git.push_counters` | `id` | operational | clear | - | - | - |
| `git.push_counters` | `last_order` | operational | clear | - | - | the number the last push was given |
| `git.push_mirror_schedules` | `org_id` | operational | clear | - | - | - |
| `git.push_mirror_schedules` | `id` | operational | clear | - | - | - |
| `git.push_mirror_schedules` | `due_at` | operational | clear | - | - | when the job of the interval is next due |
| `git.push_mirror_states` | `org_id` | operational | clear | - | - | - |
| `git.push_mirror_states` | `id` | operational | clear | - | - | - |
| `git.push_mirror_states` | `state` | operational | clear | - | - | - |
| `git.push_mirror_states` | `due_gen` | operational | clear | - | - | counts the changes that make the target out of date |
| `git.push_mirror_states` | `queued_gen` | operational | clear | - | - | the count the item out now brings the target to |
| `git.push_mirror_states` | `item_id` | operational | clear | - | - | the Station item that is out, when state is queued |
| `git.push_mirror_states` | `attempts` | operational | clear | - | - | failed pushes in a row |
| `git.push_mirror_states` | `next_due_at` | operational | clear | - | - | when the next push may be queued |
| `git.push_mirror_states` | `last_success_at` | operational | clear | - | - | - |
| `git.push_mirror_states` | `last_result` | operational | clear | - | - | the result code the Station reported for the last push, never a message from the target |
| `git.push_mirrors` | `org_id` | operational | clear | - | - | - |
| `git.push_mirrors` | `id` | operational | clear | - | - | - |
| `git.push_mirrors` | `repository_id` | operational | clear | - | - | - |
| `git.push_mirrors` | `target_url` | operational | clear | - | - | where to push, an https address, never holding a password or token |
| `git.push_mirrors` | `credential_store` | operational | clear | - | - | the name of the store a Station resolves the credential in, a reference, never a value |
| `git.push_mirrors` | `credential_key` | operational | clear | - | - | the key in that store, a reference, never a value |
| `git.push_mirrors` | `prune_mode` | operational | clear | - | - | whether a push takes away the refs the source no longer has: off, on, or on even when that is every ref under a prefix |
| `git.push_mirrors` | `pool_id` | operational | clear | - | - | the pool of Stations that does the push |
| `git.push_mirrors` | `interval_ms` | operational | clear | - | - | milliseconds between pushes when nothing was pushed to the repository, zero for none |
| `git.push_mirrors` | `refs_filter` | operational | clear | - | - | the ref prefixes that are copied |
| `git.push_mirrors` | `is_enabled` | operational | clear | - | - | - |
| `git.push_mirrors` | `allow_internal` | operational | clear | - | - | whether the address may be a name or a private address inside a network, which a person chose on purpose with a fresh passkey, and the Station must allow the host too |
| `git.push_mirrors` | `created_at` | operational | clear | - | - | - |
| `git.ref_rules` | `org_id` | operational | clear | - | - | - |
| `git.ref_rules` | `id` | operational | clear | - | - | - |
| `git.ref_rules` | `repository_id` | operational | clear | - | - | the repository the rule is of, none for a rule of the Organization |
| `git.ref_rules` | `pattern` | operational | clear | - | - | the full ref names the rule covers |
| `git.ref_rules` | `allow_delete` | operational | clear | - | - | - |
| `git.ref_rules` | `allow_force` | operational | clear | - | - | - |
| `git.ref_rules` | `allow_direct` | operational | clear | - | - | - |
| `git.ref_rules` | `allow_create` | operational | clear | - | - | - |
| `git.ref_rules` | `creator_ids` | operational | clear | - | - | who may make a ref the rule covers although creation is not allowed, by id |
| `git.ref_rules` | `bypass_ids` | operational | clear | - | - | who may do what the rule forbids, by id, and every use is recorded with the reason |
| `git.ref_rules` | `bypass_reason` | operational | clear | - | - | why those may bypass the rule, shown with every use |
| `git.ref_rules` | `is_default` | operational | clear | - | - | made with the repository for its default branch, not by a person |
| `git.ref_rules` | `created_at` | operational | clear | - | - | - |
| `git.ref_rules` | `made_by` | operational | clear | - | - | who made the rule, by id of the person, service account or token that acted |
| `git.ref_rules` | `approval_asks` | operational | clear | - | - | fresh_only is an approval of the latest commit, not_by_author and not_by_pusher are whose does not count, empty asks nothing |
| `git.ref_rules` | `required_approvals` | operational | clear | - | - | how many approvals that count a pull request into a branch of the rule needs, empty for none |
| `git.ref_rules` | `required_checks` | operational | clear | - | - | the checks that must have passed for the commit that is merged, each a pipeline or a pipeline and a step with a slash between, empty for none |
| `git.repositories` | `org_id` | operational | clear | - | - | - |
| `git.repositories` | `id` | operational | clear | - | - | - |
| `git.repositories` | `name` | operational | clear | - | - | an address, like the slug of an Organization: the last segment of the clone address, letters, digits, dot, dash and underscore |
| `git.repositories` | `name_key` | operational | clear | - | - | the name in lower case, as bytes |
| `git.repositories` | `visibility` | operational | clear | - | - | - |
| `git.repositories` | `default_branch` | operational | clear | - | - | a branch name without refs/heads/ |
| `git.repositories` | `is_archived` | operational | clear | - | - | - |
| `git.repositories` | `git_server_id` | operational | clear | - | - | the Git server that holds the data of the repository |
| `git.repositories` | `state` | operational | clear | - | - | - |
| `git.repositories` | `version` | operational | clear | - | - | - |
| `git.repositories` | `trashed_at` | operational | clear | - | - | - |
| `git.repositories` | `created_at` | operational | clear | - | - | - |
| `git.repositories` | `updated_at` | operational | clear | - | - | - |
| `git.repositories` | `purging_at` | operational | clear | - | - | when the purge of a repository of the trash began, which is erased a batch at a time and removed after the last |
| `git.repositories` | `default_branch_set_at` | operational | clear | - | - | when the default branch was last made another one, empty when it has not been |
| `git.repositories` | `default_push_opened_at` | operational | clear | - | - | when an Owner let everyone who may push move the default branch, not set while only maintainers and Owners may |
| `git.repository_storage` | `org_id` | operational | clear | - | - | - |
| `git.repository_storage` | `id` | operational | clear | - | - | the id of the repository |
| `git.repository_storage` | `state` | operational | clear | - | - | preparing or failed |
| `git.repository_storage` | `reason` | operational | clear | - | - | why the making failed, in one of a few fixed sentences |
| `git.repository_storage` | `changed_at` | operational | clear | - | - | when the making was last asked for, or failed |
| `git.servers` | `org_id` | operational | clear | - | - | - |
| `git.servers` | `id` | operational | clear | - | - | - |
| `git.servers` | `name` | operational | clear | - | - | a name an administrator gives, letters, digits, dot, dash and underscore |
| `git.servers` | `name_key` | operational | clear | - | - | the name in lower case, as bytes |
| `git.servers` | `run_by` | operational | clear | - | - | who runs the Git server: the platform or the customer |
| `git.servers` | `state` | operational | clear | - | - | - |
| `git.servers` | `is_default` | operational | clear | - | - | the Git server of a repository that names none |
| `git.servers` | `created_at` | operational | clear | - | - | - |
| `git.servers` | `updated_at` | operational | clear | - | - | - |
| `inventory.field_definitions` | `org_id` | operational | clear | - | - | - |
| `inventory.field_definitions` | `id` | operational | clear | - | - | - |
| `inventory.field_definitions` | `level` | operational | clear | - | - | product or project |
| `inventory.field_definitions` | `key` | operational | clear | - | - | the stable lower-case key the API names the field by |
| `inventory.field_definitions` | `label` | operational | clear | - | - | the name people read for the field |
| `inventory.field_definitions` | `type` | operational | clear | - | - | text, choice, number, date, person, group, yes_no or link |
| `inventory.field_definitions` | `choices` | operational | clear | - | - | the values a choice field takes |
| `inventory.field_definitions` | `is_required` | operational | clear | - | - | whether a record must have a value |
| `inventory.field_definitions` | `editable_by` | operational | clear | - | - | manager for anyone who may manage the inventory, owner for the owner of the record only |
| `inventory.field_definitions` | `retired_at` | operational | clear | - | - | when the field was retired so no new value is given, null while in use |
| `inventory.field_definitions` | `version` | operational | clear | - | - | - |
| `inventory.field_definitions` | `created_at` | operational | clear | - | - | - |
| `inventory.field_definitions` | `updated_at` | operational | clear | - | - | - |
| `inventory.field_values` | `org_id` | operational | clear | - | - | - |
| `inventory.field_values` | `id` | operational | clear | - | - | - |
| `inventory.field_values` | `definition_id` | operational | clear | - | - | the id of the field definition |
| `inventory.field_values` | `level` | operational | clear | - | - | product or project |
| `inventory.field_values` | `subject_id` | operational | clear | - | - | the id of the Product or Project |
| `inventory.field_values` | `path` | operational | clear | - | - | the path of the Project, empty for a Product, as it was at the last write of its facts |
| `inventory.field_values` | `value` | operational | clear | - | - | the value as canonical text, no secret |
| `inventory.field_values` | `updated_at` | operational | clear | - | - | - |
| `inventory.identifier_schemes` | `org_id` | operational | clear | - | - | - |
| `inventory.identifier_schemes` | `id` | operational | clear | - | - | - |
| `inventory.identifier_schemes` | `key` | operational | clear | - | - | the stable lower-case key the API names the scheme by |
| `inventory.identifier_schemes` | `label` | operational | clear | - | - | the name people read for the scheme |
| `inventory.identifier_schemes` | `pattern` | operational | clear | - | - | a regular expression a whole value must match, when set |
| `inventory.identifier_schemes` | `is_unique` | operational | clear | - | - | whether a value is held by one record only in the scheme, held by the database |
| `inventory.identifier_schemes` | `levels` | operational | clear | - | - | the levels whose records may carry the scheme |
| `inventory.identifier_schemes` | `required_levels` | operational | clear | - | - | the levels whose records must carry the scheme |
| `inventory.identifier_schemes` | `retired_at` | operational | clear | - | - | when the scheme was retired so no new value is given, null while in use |
| `inventory.identifier_schemes` | `version` | operational | clear | - | - | - |
| `inventory.identifier_schemes` | `created_at` | operational | clear | - | - | - |
| `inventory.identifier_schemes` | `updated_at` | operational | clear | - | - | - |
| `inventory.identifiers` | `org_id` | operational | clear | - | - | - |
| `inventory.identifiers` | `id` | operational | clear | - | - | - |
| `inventory.identifiers` | `level` | operational | clear | - | - | product or project |
| `inventory.identifiers` | `subject_id` | operational | clear | - | - | the id of the Product or Project |
| `inventory.identifiers` | `scheme_id` | operational | clear | - | - | the id of the scheme |
| `inventory.identifiers` | `path` | operational | clear | - | - | the path of the Project, empty for a Product, as it was at the last write of its facts |
| `inventory.identifiers` | `value` | operational | clear | - | - | the identifier as the other system gives it, no secret |
| `inventory.identifiers` | `is_unique` | operational | clear | - | - | a copy of the scheme flag, so the database holds a value unique within its scheme |
| `inventory.identifiers` | `created_at` | operational | clear | - | - | - |
| `inventory.level_names` | `org_id` | operational | clear | - | - | - |
| `inventory.level_names` | `id` | operational | clear | - | - | - |
| `inventory.level_names` | `level` | operational | clear | - | - | product, project or component |
| `inventory.level_names` | `singular` | operational | clear | - | - | the name of one record of the level |
| `inventory.level_names` | `plural` | operational | clear | - | - | the name of many records of the level |
| `inventory.level_names` | `version` | operational | clear | - | - | - |
| `inventory.level_names` | `updated_at` | operational | clear | - | - | - |
| `inventory.products` | `org_id` | operational | clear | - | - | - |
| `inventory.products` | `id` | operational | clear | - | - | - |
| `inventory.products` | `name` | operational | clear | - | - | a label for people to read, no secret |
| `inventory.products` | `slug` | operational | clear | - | - | the short name the Product is found by, lower case, unique in the Organization |
| `inventory.products` | `description` | operational | clear | - | - | what the Product is for, free text, no secret |
| `inventory.products` | `owner_id` | operational | clear | - | - | the id of the member accountable for the Product for the business, never a name |
| `inventory.products` | `importance` | operational | clear | - | - | critical, high, medium or low, when set |
| `inventory.products` | `source` | operational | clear | - | - | manual when a person wrote it, default when the platform filled it, external when a connected system gave it |
| `inventory.products` | `is_archived` | operational | clear | - | - | - |
| `inventory.products` | `has_words_pending` | operational | clear | - | - | true while a background job still rewrites the words of the Product name in its Projects after a rename |
| `inventory.products` | `words_gen` | operational | clear | - | - | counts the renames, so a job of an older rename stops when a newer one began |
| `inventory.products` | `words_touched_at` | operational | clear | - | - | when the rename began or the last batch of its words job ran, so a job that stopped making progress is found and queued again |
| `inventory.products` | `version` | operational | clear | - | - | - |
| `inventory.products` | `created_at` | operational | clear | - | - | - |
| `inventory.products` | `updated_at` | operational | clear | - | - | - |
| `inventory.project_facts` | `org_id` | operational | clear | - | - | - |
| `inventory.project_facts` | `id` | operational | clear | - | - | the id of the kernel Project, which this row adds facts to |
| `inventory.project_facts` | `description` | operational | clear | - | - | what the Project is for, free text, no secret |
| `inventory.project_facts` | `owner_id` | operational | clear | - | - | the id of the member accountable for the Project, never a name |
| `inventory.project_facts` | `support_group` | operational | clear | - | - | a label of the group that supports it, no name of a person |
| `inventory.project_facts` | `importance` | operational | clear | - | - | critical, high, medium or low, when set |
| `inventory.project_facts` | `product_id` | operational | clear | - | - | the Product the Project is part of, when it is part of one |
| `inventory.project_facts` | `links` | operational | clear | - | - | a JSON array of label and url pairs with http or https addresses, no credential |
| `inventory.project_facts` | `path` | operational | clear | - | - | the path of the Project as it was at the last write of its facts |
| `inventory.project_facts` | `source` | operational | clear | - | - | manual when a person wrote any of it, default when the platform filled it, external when a connected system gave it |
| `inventory.project_facts` | `version` | operational | clear | - | - | - |
| `inventory.project_facts` | `created_at` | operational | clear | - | - | - |
| `inventory.project_facts` | `updated_at` | operational | clear | - | - | - |
| `inventory.project_tags` | `org_id` | operational | clear | - | - | - |
| `inventory.project_tags` | `id` | operational | clear | - | - | - |
| `inventory.project_tags` | `tag` | operational | clear | - | - | a lower-case label |
| `inventory.project_tags` | `project_id` | operational | clear | - | - | the id of the kernel Project |
| `inventory.project_tags` | `path` | operational | clear | - | - | the path of the Project as it was at the last write of its facts |
| `inventory.project_tags` | `created_at` | operational | clear | - | - | - |
| `inventory.search_terms` | `org_id` | operational | clear | - | - | - |
| `inventory.search_terms` | `id` | operational | clear | - | - | - |
| `inventory.search_terms` | `term` | operational | clear | - | - | a lower-case word of the path, description, support group or tags, no secret |
| `inventory.search_terms` | `project_id` | operational | clear | - | - | the id of the kernel Project |
| `inventory.search_terms` | `path` | operational | clear | - | - | the path of the Project as it was at the last write of its facts |
| `inventory.stars` | `org_id` | operational | clear | - | - | - |
| `inventory.stars` | `id` | operational | clear | - | - | - |
| `inventory.stars` | `member_id` | operational | clear | - | - | the id of the member who starred, never a name |
| `inventory.stars` | `project_id` | operational | clear | - | - | the id of the kernel Project |
| `inventory.stars` | `path` | operational | clear | - | - | the path of the Project as it was at the last write of its facts |
| `inventory.stars` | `created_at` | operational | clear | - | - | - |
| `kernel.access_feed` | `id` | operational | clear | - | - | - |
| `kernel.access_feed` | `txn_at` | operational | clear | - | - | - |
| `kernel.access_feed` | `txid` | operational | clear | - | - | - |
| `kernel.access_feed` | `kind` | operational | clear | - | - | - |
| `kernel.access_feed` | `session_id` | operational | clear | - | - | - |
| `kernel.access_feed` | `operator_id` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `id` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `recorded_at` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `cell` | operational | clear | - | - | - |
| `kernel.audit_outbox` | `reason` | operational | clear | - | - | a reason from the kernel own list of reasons |
| `kernel.audit_outbox` | `subject_id` | operational | clear | - | - | the id of what the event is about, a random identifier and no attribute of anyone |
| `kernel.blob_candidates` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_candidates` | `id` | operational | clear | - | - | - |
| `kernel.blob_candidates` | `object_id` | operational | clear | - | - | - |
| `kernel.blob_candidates` | `due_at` | operational | clear | - | - | - |
| `kernel.blob_candidates` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_growing` | `id` | operational | clear | - | - | - |
| `kernel.blob_growing` | `kind_name` | operational | clear | - | - | a kind the part declares in code |
| `kernel.blob_growing` | `state` | operational | clear | - | - | - |
| `kernel.blob_growing` | `store` | operational | clear | - | - | the id of a store the operator registered |
| `kernel.blob_growing` | `seal_mode` | operational | clear | - | - | - |
| `kernel.blob_growing` | `key_version` | operational | clear | - | - | the version of the Organization data key, never a key |
| `kernel.blob_growing` | `placement_generation` | operational | clear | - | - | - |
| `kernel.blob_growing` | `holder_name` | operational | clear | - | - | the kind of record, a name from the code of a part |
| `kernel.blob_growing` | `holder_id` | operational | clear | - | - | - |
| `kernel.blob_growing` | `lease_token` | operational | clear | - | - | - |
| `kernel.blob_growing` | `lease_expires_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `plain_size` | operational | clear | - | - | - |
| `kernel.blob_growing` | `size` | operational | clear | - | - | - |
| `kernel.blob_growing` | `segments` | operational | clear | - | - | - |
| `kernel.blob_growing` | `reserved_bytes` | operational | clear | - | - | - |
| `kernel.blob_growing` | `slices` | operational | clear | - | - | - |
| `kernel.blob_growing` | `slice_bytes` | operational | clear | - | - | - |
| `kernel.blob_growing` | `slice_objects` | operational | clear | - | - | - |
| `kernel.blob_growing` | `content_digest_sealed` | customer-content | sealed | checking that the object made from the parts is the content the writer declared | `row-lifetime` | the SHA-256 of the plaintext |
| `kernel.blob_growing` | `content_check` | operational | clear | - | - | - |
| `kernel.blob_growing` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `written_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `committed_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `composed_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `quarantined_at` | operational | clear | - | - | - |
| `kernel.blob_growing` | `digest_state_sealed` | customer-content | sealed | checking the digest a client declares for an object it uploads in parts, against the bytes the kernel received | `row-lifetime` | the internal state of a running SHA-256 over the plaintext, which stands for exactly the bytes in plain_size |
| `kernel.blob_growing_parts` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_growing_parts` | `id` | operational | clear | - | - | - |
| `kernel.blob_growing_parts` | `object_id` | operational | clear | - | - | - |
| `kernel.blob_growing_parts` | `plain_offset` | operational | clear | - | - | - |
| `kernel.blob_growing_parts` | `plain_size` | operational | clear | - | - | - |
| `kernel.blob_growing_parts` | `size` | operational | clear | - | - | - |
| `kernel.blob_growing_parts` | `checksum` | operational | clear | - | - | the SHA-256 of the stored bytes of the part, which for a sealed part are ciphertext |
| `kernel.blob_growing_parts` | `content_digest_sealed` | customer-content | sealed | telling a repeated append from different content at the same place | `row-lifetime` | the SHA-256 of the plaintext of the part |
| `kernel.blob_growing_parts` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_holds` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_holds` | `id` | operational | clear | - | - | - |
| `kernel.blob_holds` | `object_id` | operational | clear | - | - | - |
| `kernel.blob_holds` | `holder_name` | operational | clear | - | - | the kind of record that placed the hold, a name from the code of a part |
| `kernel.blob_holds` | `holder_id` | operational | clear | - | - | - |
| `kernel.blob_holds` | `holder_kind` | operational | clear | - | - | - |
| `kernel.blob_holds` | `placed_at` | operational | clear | - | - | - |
| `kernel.blob_holds` | `released_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_objects` | `id` | operational | clear | - | - | - |
| `kernel.blob_objects` | `kind_name` | operational | clear | - | - | a kind the part declares in code |
| `kernel.blob_objects` | `state` | operational | clear | - | - | - |
| `kernel.blob_objects` | `store` | operational | clear | - | - | - |
| `kernel.blob_objects` | `store_key` | operational | clear | - | - | made of the Organization, the kind and the generated id only |
| `kernel.blob_objects` | `size` | operational | clear | - | - | - |
| `kernel.blob_objects` | `plain_size` | operational | clear | - | - | - |
| `kernel.blob_objects` | `checksum` | operational | clear | - | - | the SHA-256 of the stored bytes, which for a sealed object are ciphertext |
| `kernel.blob_objects` | `checksum_alg` | operational | clear | - | - | - |
| `kernel.blob_objects` | `part_size` | operational | clear | - | - | - |
| `kernel.blob_objects` | `part_count` | operational | clear | - | - | - |
| `kernel.blob_objects` | `seal_mode` | operational | clear | - | - | - |
| `kernel.blob_objects` | `key_version` | operational | clear | - | - | the version of the Organization data key, never a key |
| `kernel.blob_objects` | `content_digest_sealed` | customer-content | sealed | checking that the stored bytes are the content that was uploaded | `row-lifetime` | the SHA-256 of the plaintext, which tells whether the content equals a known file |
| `kernel.blob_objects` | `content_digest_bidx` | customer-content | blind of `content_digest_sealed` | finding the same content again within one scope of the Organization | `row-lifetime` | - |
| `kernel.blob_objects` | `content_check` | operational | clear | - | - | - |
| `kernel.blob_objects` | `content_scope` | operational | clear | - | - | the id of the repository the content belongs to, never a name |
| `kernel.blob_objects` | `is_cache` | operational | clear | - | - | - |
| `kernel.blob_objects` | `source_object_id` | operational | clear | - | - | - |
| `kernel.blob_objects` | `retention_ends_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `last_used_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `expires_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `quarantined_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `tombstoned_at` | operational | clear | - | - | - |
| `kernel.blob_objects` | `remove_at` | operational | clear | - | - | - |
| `kernel.blob_parts` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_parts` | `id` | operational | clear | - | - | - |
| `kernel.blob_parts` | `session_id` | operational | clear | - | - | - |
| `kernel.blob_parts` | `part_number` | operational | clear | - | - | - |
| `kernel.blob_parts` | `size` | operational | clear | - | - | - |
| `kernel.blob_parts` | `checksum` | operational | clear | - | - | the SHA-256 of the stored bytes of the part, which for a sealed part are ciphertext |
| `kernel.blob_parts` | `etag` | operational | clear | - | - | - |
| `kernel.blob_parts` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_placements` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_placements` | `id` | operational | clear | - | - | - |
| `kernel.blob_placements` | `kind_name` | operational | clear | - | - | a kind the part declares in code |
| `kernel.blob_placements` | `store` | operational | clear | - | - | the id of a store the operator registered |
| `kernel.blob_placements` | `allowed_stores` | operational | clear | - | - | - |
| `kernel.blob_placements` | `allowed_regions` | operational | clear | - | - | - |
| `kernel.blob_placements` | `retention_days` | operational | clear | - | - | - |
| `kernel.blob_placements` | `lifetime_days` | operational | clear | - | - | - |
| `kernel.blob_placements` | `undo_ms` | operational | clear | - | - | - |
| `kernel.blob_placements` | `seal_mode` | operational | clear | - | - | - |
| `kernel.blob_placements` | `generation` | operational | clear | - | - | - |
| `kernel.blob_placements` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_placements` | `updated_at` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `id` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `slice` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `d_free_bytes` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `d_free_objects` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `d_used_bytes` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `d_used_objects` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `d_held_bytes` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `d_held_objects` | operational | clear | - | - | - |
| `kernel.blob_quota_changes` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_quota_slices` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_quota_slices` | `id` | operational | clear | - | - | - |
| `kernel.blob_quota_slices` | `slice` | operational | clear | - | - | - |
| `kernel.blob_quota_slices` | `free_bytes` | operational | clear | - | - | - |
| `kernel.blob_quota_slices` | `free_objects` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `id` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `used_bytes` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `used_objects` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `held_bytes` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `held_objects` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `erasing_at` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `erase_due_at` | operational | clear | - | - | - |
| `kernel.blob_quota_totals` | `limits_synced_at` | operational | clear | - | - | - |
| `kernel.blob_refs` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_refs` | `id` | operational | clear | - | - | - |
| `kernel.blob_refs` | `object_id` | operational | clear | - | - | - |
| `kernel.blob_refs` | `holder_name` | operational | clear | - | - | the kind of record, a name from the code of a part |
| `kernel.blob_refs` | `holder_id` | operational | clear | - | - | - |
| `kernel.blob_refs` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `org_id` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `id` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `kind_name` | operational | clear | - | - | a kind the part declares in code |
| `kernel.blob_sessions` | `state` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `store` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `store_key` | operational | clear | - | - | made of the Organization, the kind and the generated id only |
| `kernel.blob_sessions` | `upload_token` | operational | clear | - | - | the id the store gave the multipart upload |
| `kernel.blob_sessions` | `is_multipart` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `size` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `plain_size` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `part_size` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `part_count` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `seal_mode` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `key_version` | operational | clear | - | - | the version of the Organization data key, never a key |
| `kernel.blob_sessions` | `content_digest_sealed` | customer-content | sealed | checking that the uploaded bytes are the content declared or computed | `row-lifetime` | the SHA-256 of the plaintext |
| `kernel.blob_sessions` | `content_check` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `content_scope` | operational | clear | - | - | the id of the repository the content belongs to, never a name |
| `kernel.blob_sessions` | `is_cache` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `source_object_id` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `holder_name` | operational | clear | - | - | the kind of record, a name from the code of a part |
| `kernel.blob_sessions` | `holder_id` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `retention_days` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `lifetime_days` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `slices` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `slice_bytes` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `slice_objects` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `closed_reason` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `created_at` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `expires_at` | operational | clear | - | - | - |
| `kernel.blob_sessions` | `finished_at` | operational | clear | - | - | - |
| `kernel.cell_entries` | `id` | operational | clear | - | - | - |
| `kernel.cell_entries` | `txn_at` | operational | clear | - | - | - |
| `kernel.cell_entries` | `happened_at` | operational | clear | - | - | - |
| `kernel.cell_entries` | `cell` | operational | clear | - | - | - |
| `kernel.cell_entries` | `topic` | operational | clear | - | - | a reason from the kernel own list of reasons |
| `kernel.cell_entries` | `actor_kind` | operational | clear | - | - | - |
| `kernel.cell_entries` | `operator_ref` | personal | ref | saying which operator did the work | `row-lifetime` | the uuid the identity part gives the operator, never a name or an address |
| `kernel.cell_entries` | `subject_org_id` | operational | clear | - | - | - |
| `kernel.cell_entries` | `facts` | operational | clear | - | - | ids, counts and states only, never an Organization content |
| `kernel.cell_entries` | `entry_sum` | operational | clear | - | - | - |
| `kernel.ceremonies` | `id` | operational | clear | - | - | - |
| `kernel.ceremonies` | `kind` | operational | clear | - | - | - |
| `kernel.ceremonies` | `challenge` | operational | clear | - | - | random bytes sent to the browser to be signed, which sign nothing by themselves |
| `kernel.ceremonies` | `binding_sealed` | secret | sealed | binding a ceremony to the browser that started it | `1d` | the SHA-256 of the cookie of the ceremony, sealed with the row id as the row |
| `kernel.ceremonies` | `handle_sealed` | personal | sealed | the user handle a passkey being registered is made for, until the registration ends | `1d` | - |
| `kernel.ceremonies` | `session_id` | operational | clear | - | - | - |
| `kernel.ceremonies` | `host_code_id` | operational | clear | - | - | - |
| `kernel.ceremonies` | `operator_id` | operational | clear | - | - | - |
| `kernel.ceremonies` | `expires_at` | operational | clear | - | - | - |
| `kernel.ceremonies` | `used_at` | operational | clear | - | - | - |
| `kernel.ceremonies` | `created_at` | operational | clear | - | - | - |
| `kernel.delegation_uses` | `org_id` | operational | clear | - | - | - |
| `kernel.delegation_uses` | `id` | operational | clear | - | - | - |
| `kernel.delegation_uses` | `delegation_id` | operational | clear | - | - | - |
| `kernel.delegation_uses` | `operation` | operational | clear | - | - | the operation of the contract |
| `kernel.delegation_uses` | `request_ref` | operational | clear | - | - | the request, which the ledger entries of what was done also carry |
| `kernel.delegation_uses` | `used_at` | operational | clear | - | - | - |
| `kernel.delegations` | `org_id` | operational | clear | - | - | - |
| `kernel.delegations` | `id` | operational | clear | - | - | - |
| `kernel.delegations` | `token_id` | operational | clear | - | - | the one API token that may use it |
| `kernel.delegations` | `maker_id` | operational | clear | - | - | the member who made it, a random id, whose present rights it lends |
| `kernel.delegations` | `is_everything` | operational | clear | - | - | whether it covers every operation a delegation may stand in for, or only its areas |
| `kernel.delegations` | `areas` | operational | clear | - | - | - |
| `kernel.delegations` | `secrets` | operational | clear | - | - | the only stores and keys a decision made by it may name: names, never a value |
| `kernel.delegations` | `allow_irreversible` | operational | clear | - | - | whether it may be used for what cannot be undone |
| `kernel.delegations` | `allow_mcp` | operational | clear | - | - | whether it may be used through the tools endpoint |
| `kernel.delegations` | `networks` | operational | clear | - | - | the address ranges it may be used from, none for anywhere |
| `kernel.delegations` | `created_at` | operational | clear | - | - | - |
| `kernel.delegations` | `expires_at` | operational | clear | - | - | - |
| `kernel.delegations` | `ended_at` | operational | clear | - | - | - |
| `kernel.delegations` | `ended_by` | operational | clear | - | - | - |
| `kernel.deploy_key_repositories` | `key_id` | operational | clear | - | - | - |
| `kernel.deploy_key_repositories` | `repository_id` | operational | clear | - | - | - |
| `kernel.deploy_keys` | `id` | operational | clear | - | - | - |
| `kernel.deploy_keys` | `organization_id` | operational | clear | - | - | - |
| `kernel.deploy_keys` | `name` | operational | clear | - | - | what the Organization called the key to tell its programs apart, such as the tool that uses it, never a person |
| `kernel.deploy_keys` | `key_type` | operational | clear | - | - | - |
| `kernel.deploy_keys` | `key_sha256` | public | clear | - | - | the SHA256 hash that names the key, the fingerprint ssh-keygen shows, of the public key, which is public too, unique among all SSH keys of the installation |
| `kernel.deploy_keys` | `public_key` | public | clear | - | - | the public key in the OpenSSH format |
| `kernel.deploy_keys` | `allow_write` | operational | clear | - | - | whether the key may push as well as fetch, which it may not unless that was asked for |
| `kernel.deploy_keys` | `created_by` | operational | clear | - | - | the member of the Organization who added the key, a random id |
| `kernel.deploy_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.deploy_keys` | `expires_at` | operational | clear | - | - | when the key stops signing in, unset for a key that does not expire |
| `kernel.deploy_keys` | `last_used_at` | operational | clear | - | - | when the key last signed in, kept to the hour |
| `kernel.directory_keys` | `id` | operational | clear | - | - | - |
| `kernel.directory_keys` | `purpose` | operational | clear | - | - | - |
| `kernel.directory_keys` | `version` | operational | clear | - | - | - |
| `kernel.directory_keys` | `state` | operational | clear | - | - | - |
| `kernel.directory_keys` | `kek_ref` | operational | clear | - | - | the name of a key-encryption key at the key service, which holds the key itself |
| `kernel.directory_keys` | `key_wrapped` | secret | wrapped | - | - | - |
| `kernel.directory_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.directory_keys` | `retired_at` | operational | clear | - | - | - |
| `kernel.external_identities` | `org_id` | operational | clear | - | - | - |
| `kernel.external_identities` | `id` | operational | clear | - | - | - |
| `kernel.external_identities` | `connection_id` | operational | clear | - | - | - |
| `kernel.external_identities` | `member_id` | operational | clear | - | - | a random id of the member in this Organization only |
| `kernel.external_identities` | `subject_sealed` | personal | sealed | the id the provider gave the account, to match a sign-in to its member | `row-lifetime` | - |
| `kernel.external_identities` | `subject_bidx` | personal | blind of `subject_sealed` | finding the member an account belongs to, by the connection, the issuer and the subject together | `row-lifetime` | - |
| `kernel.external_identities` | `linked_at` | operational | clear | - | - | - |
| `kernel.graph_edges` | `org_id` | operational | clear | - | - | - |
| `kernel.graph_edges` | `id` | operational | clear | - | - | - |
| `kernel.graph_edges` | `kind_name` | operational | clear | - | - | a kind a kernel part or a module declares |
| `kernel.graph_edges` | `from_id` | operational | clear | - | - | - |
| `kernel.graph_edges` | `to_id` | operational | clear | - | - | - |
| `kernel.graph_edges` | `props` | operational | clear | - | - | only the typed properties the kind declares, bounded |
| `kernel.graph_edges` | `how` | operational | clear | - | - | - |
| `kernel.graph_edges` | `writer` | operational | clear | - | - | - |
| `kernel.graph_edges` | `operation` | operational | clear | - | - | the name of an operation of the API, from the code |
| `kernel.graph_edges` | `request` | operational | clear | - | - | the id of the request or job, made by the server |
| `kernel.graph_edges` | `begun_at` | operational | clear | - | - | - |
| `kernel.graph_edges` | `ended_at` | operational | clear | - | - | - |
| `kernel.graph_edges` | `ended_request` | operational | clear | - | - | the id of the request or job, made by the server |
| `kernel.graph_edges` | `spans` | operational | clear | - | - | how many spans this edge has had, this one included, and a span with none counts one |
| `kernel.graph_edges` | `out_far_id` | operational | clear | - | - | derived from the kind of the edge and of the node it goes into |
| `kernel.graph_edges` | `in_far_id` | operational | clear | - | - | derived from the kind of the edge and of the node it comes out of |
| `kernel.graph_evidence` | `org_id` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `id` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `scope_id` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `rank` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `subject_id` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `file_id` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `file` | operational | clear | - | - | a path in a repository |
| `kernel.graph_evidence` | `kind_name` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `key` | operational | clear | - | - | the stable external name of a thing of the platform |
| `kernel.graph_evidence` | `from_key` | operational | clear | - | - | the stable external name of a thing of the platform |
| `kernel.graph_evidence` | `from_kind_name` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `to_kind_name` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `to_key` | operational | clear | - | - | the stable external name of a thing of the platform |
| `kernel.graph_evidence` | `how` | operational | clear | - | - | - |
| `kernel.graph_evidence` | `props` | operational | clear | - | - | only the typed properties the kind declares, bounded |
| `kernel.graph_evidence` | `size` | operational | clear | - | - | the bytes of text of the row, counted against the limit of its scope |
| `kernel.graph_nodes` | `org_id` | operational | clear | - | - | - |
| `kernel.graph_nodes` | `id` | operational | clear | - | - | - |
| `kernel.graph_nodes` | `node_id` | operational | clear | - | - | derived from the Organization, the kind and the key |
| `kernel.graph_nodes` | `kind_name` | operational | clear | - | - | a kind a kernel part or a module declares |
| `kernel.graph_nodes` | `key` | operational | clear | - | - | the stable external name of a thing of the platform (a path, a digest, a version), never the name or address of a person and never a secret (a person is named by the id the identity part gives them) |
| `kernel.graph_nodes` | `props` | operational | clear | - | - | only the typed properties the kind declares, bounded |
| `kernel.graph_nodes` | `how` | operational | clear | - | - | - |
| `kernel.graph_nodes` | `writer` | operational | clear | - | - | - |
| `kernel.graph_nodes` | `operation` | operational | clear | - | - | the name of an operation of the API, from the code |
| `kernel.graph_nodes` | `request` | operational | clear | - | - | the id of the request or job, made by the server |
| `kernel.graph_nodes` | `begun_at` | operational | clear | - | - | - |
| `kernel.graph_nodes` | `ended_at` | operational | clear | - | - | - |
| `kernel.graph_nodes` | `ended_request` | operational | clear | - | - | the id of the request or job, made by the server |
| `kernel.graph_scopes` | `org_id` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `id` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `writer` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `source` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `about_kind_name` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `about_key` | operational | clear | - | - | the stable external name of a thing of the platform |
| `kernel.graph_scopes` | `about_id` | operational | clear | - | - | the id of the node |
| `kernel.graph_scopes` | `run_number` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `run_commit` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `cursor_rank` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `cursor_subject` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `cursor_file_id` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `is_running` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `is_closed` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `row_count` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `byte_count` | operational | clear | - | - | the bytes of text of the evidence the scope holds |
| `kernel.graph_scopes` | `done_number` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `done_commit` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `done_at` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `failed_commit` | operational | clear | - | - | - |
| `kernel.graph_scopes` | `failure` | operational | clear | - | - | why the last try of a run failed, bounded, written by the source, which puts no file contents in it |
| `kernel.graph_scopes` | `updated_at` | operational | clear | - | - | - |
| `kernel.graph_subjects` | `org_id` | operational | clear | - | - | - |
| `kernel.graph_subjects` | `id` | operational | clear | - | - | the id of the node or edge |
| `kernel.graph_subjects` | `holds` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `id` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `name` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `build` | operational | clear | - | - | a digest of the server program that looks |
| `kernel.graph_sweeps` | `after_id` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `is_done` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `has_failed` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `began_at` | operational | clear | - | - | - |
| `kernel.graph_sweeps` | `seen_at` | operational | clear | - | - | - |
| `kernel.host_codes` | `id` | operational | clear | - | - | - |
| `kernel.host_codes` | `purpose` | operational | clear | - | - | - |
| `kernel.host_codes` | `operator_id` | operational | clear | - | - | - |
| `kernel.host_codes` | `verifier_sealed` | secret | sealed | checking a code the host issued | `1d` | the SHA-256 of the code, sealed with the row id as the row |
| `kernel.host_codes` | `live` | operational | clear | - | - | - |
| `kernel.host_codes` | `attempts` | operational | clear | - | - | - |
| `kernel.host_codes` | `expires_at` | operational | clear | - | - | - |
| `kernel.host_codes` | `used_at` | operational | clear | - | - | - |
| `kernel.host_codes` | `voided_at` | operational | clear | - | - | - |
| `kernel.host_codes` | `created_at` | operational | clear | - | - | - |
| `kernel.idempotency_keys` | `org_id` | operational | clear | - | - | - |
| `kernel.idempotency_keys` | `id` | operational | clear | - | - | - |
| `kernel.idempotency_keys` | `principal_ref` | personal | ref | telling one caller from another in a retried request | `1d` | the uuid the identity part gives the caller, never a name or an address |
| `kernel.idempotency_keys` | `idem_key` | operational | clear | - | - | a token the caller makes up to name a retry, of letters, digits and four marks, never read as anything else |
| `kernel.idempotency_keys` | `operation` | operational | clear | - | - | the name of an operation of the API, from the contract |
| `kernel.idempotency_keys` | `status` | operational | clear | - | - | - |
| `kernel.idempotency_keys` | `answer_sealed` | customer-content | sealed | answering a retried request as the first was answered | `1d` | the fingerprint of the request with the body, ETag and Location of its answer, sealed under the Organization key with the row id as the row |
| `kernel.idempotency_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.idempotency_keys` | `expires_at` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `org_id` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `id` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `kind` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `connection_id` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `binding_sealed` | secret | sealed | binding the trip to the browser that started it | `1d` | the SHA-256 of the secret in the cookie |
| `kernel.identity_ceremonies` | `exchange_sealed` | secret | sealed | the nonce the token must carry and the PKCE verifier that trades the code | `1d` | - |
| `kernel.identity_ceremonies` | `session_id` | operational | clear | - | - | the session that asked, for a link and a step-up |
| `kernel.identity_ceremonies` | `invitation_id` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `return_path` | operational | clear | - | - | the page of this installation the browser goes to afterwards |
| `kernel.identity_ceremonies` | `created_at` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `expires_at` | operational | clear | - | - | - |
| `kernel.identity_ceremonies` | `used_at` | operational | clear | - | - | - |
| `kernel.identity_connections` | `org_id` | operational | clear | - | - | - |
| `kernel.identity_connections` | `id` | operational | clear | - | - | - |
| `kernel.identity_connections` | `name` | operational | clear | - | - | what the Organization called the provider, shown on its sign-in page |
| `kernel.identity_connections` | `issuer` | operational | clear | - | - | the address that names the provider, which never changes: another issuer is another connection |
| `kernel.identity_connections` | `client_name` | operational | clear | - | - | the client id the provider gave this installation, which is public |
| `kernel.identity_connections` | `client_secret_sealed` | secret | sealed | proving to the provider that a code is traded by this installation | `row-lifetime` | never shown again once it is given |
| `kernel.identity_connections` | `state` | operational | clear | - | - | - |
| `kernel.identity_connections` | `created_by` | operational | clear | - | - | the member who made the connection, a random id |
| `kernel.identity_connections` | `created_at` | operational | clear | - | - | - |
| `kernel.identity_connections` | `checked_at` | operational | clear | - | - | when the provider last answered as it must, which a connection needs before it is turned on |
| `kernel.invitations` | `org_id` | operational | clear | - | - | - |
| `kernel.invitations` | `id` | operational | clear | - | - | - |
| `kernel.invitations` | `purpose` | operational | clear | - | - | - |
| `kernel.invitations` | `role` | operational | clear | - | - | - |
| `kernel.invitations` | `verifier_sealed` | secret | sealed | checking the secret of an invitation link | `row-lifetime` | the SHA-256 of the secret, sealed under the Organization key with the row id as the row |
| `kernel.invitations` | `live` | operational | clear | - | - | - |
| `kernel.invitations` | `expires_at` | operational | clear | - | - | - |
| `kernel.invitations` | `used_at` | operational | clear | - | - | - |
| `kernel.invitations` | `voided_at` | operational | clear | - | - | - |
| `kernel.invitations` | `member_id` | operational | clear | - | - | - |
| `kernel.invitations` | `attempts` | operational | clear | - | - | the wrong tries of the link from every address together |
| `kernel.invitations` | `created_at` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `id` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `scheduled` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `pending` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `running` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `failed` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `parked` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `joined_oldest_at` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `left_oldest_at` | operational | clear | - | - | - |
| `kernel.job_count_changes` | `changed_at` | operational | clear | - | - | - |
| `kernel.job_counts` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_counts` | `scheduled` | operational | clear | - | - | - |
| `kernel.job_counts` | `pending` | operational | clear | - | - | - |
| `kernel.job_counts` | `running` | operational | clear | - | - | - |
| `kernel.job_counts` | `failed` | operational | clear | - | - | - |
| `kernel.job_counts` | `parked` | operational | clear | - | - | - |
| `kernel.job_counts` | `oldest_ready_at` | operational | clear | - | - | - |
| `kernel.job_orgs` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_orgs` | `is_ready` | operational | clear | - | - | - |
| `kernel.job_orgs` | `is_full` | operational | clear | - | - | - |
| `kernel.job_orgs` | `due_at` | operational | clear | - | - | - |
| `kernel.job_orgs` | `weight` | operational | clear | - | - | - |
| `kernel.job_orgs` | `needs` | operational | clear | - | - | what the ready jobs of the Organization need that not every server has |
| `kernel.job_schedules` | `id` | operational | clear | - | - | - |
| `kernel.job_schedules` | `name` | operational | clear | - | - | - |
| `kernel.job_schedules` | `period_ms` | operational | clear | - | - | - |
| `kernel.job_schedules` | `next_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `fence` | operational | clear | - | - | - |
| `kernel.job_schedules` | `last_fired_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `fired_by` | operational | clear | - | - | the name of a server |
| `kernel.job_schedules` | `running_until_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `last_finished_at` | operational | clear | - | - | - |
| `kernel.job_schedules` | `late_ms` | operational | clear | - | - | - |
| `kernel.job_schedules` | `missed_periods` | operational | clear | - | - | - |
| `kernel.job_schedules` | `late_reason` | operational | clear | - | - | why a run was late, in the kernel words |
| `kernel.job_servers` | `id` | operational | clear | - | - | - |
| `kernel.job_servers` | `name` | operational | clear | - | - | the name of a server |
| `kernel.job_servers` | `seen_at` | operational | clear | - | - | - |
| `kernel.job_servers` | `is_saturated` | operational | clear | - | - | - |
| `kernel.job_servers` | `has` | operational | clear | - | - | what the server has that a job may need, unset for a server that does not say |
| `kernel.job_singletons` | `id` | operational | clear | - | - | - |
| `kernel.job_singletons` | `name` | operational | clear | - | - | - |
| `kernel.job_singletons` | `holder` | operational | clear | - | - | the name of a server |
| `kernel.job_singletons` | `fence` | operational | clear | - | - | - |
| `kernel.job_singletons` | `lease_expires_at` | operational | clear | - | - | - |
| `kernel.job_wakes` | `id` | operational | clear | - | - | - |
| `kernel.job_wakes` | `organization_id` | operational | clear | - | - | - |
| `kernel.job_wakes` | `is_ready` | operational | clear | - | - | - |
| `kernel.job_wakes` | `is_full_clear` | operational | clear | - | - | - |
| `kernel.job_wakes` | `due_at` | operational | clear | - | - | - |
| `kernel.job_wakes` | `needs` | operational | clear | - | - | what the ready job the wake is about needs of the server that runs it |
| `kernel.jobs` | `org_id` | operational | clear | - | - | - |
| `kernel.jobs` | `id` | operational | clear | - | - | - |
| `kernel.jobs` | `topic` | operational | clear | - | - | - |
| `kernel.jobs` | `payload_version` | operational | clear | - | - | - |
| `kernel.jobs` | `state` | operational | clear | - | - | - |
| `kernel.jobs` | `priority` | operational | clear | - | - | - |
| `kernel.jobs` | `run_at` | operational | clear | - | - | - |
| `kernel.jobs` | `dedup_key` | operational | clear | - | - | made from identifiers by the module that enqueues the job, never from personal data |
| `kernel.jobs` | `attempts` | operational | clear | - | - | - |
| `kernel.jobs` | `releases` | operational | clear | - | - | - |
| `kernel.jobs` | `max_attempts` | operational | clear | - | - | - |
| `kernel.jobs` | `timeout_ms` | operational | clear | - | - | - |
| `kernel.jobs` | `fence` | operational | clear | - | - | - |
| `kernel.jobs` | `lease_expires_at` | operational | clear | - | - | - |
| `kernel.jobs` | `leased_by` | operational | clear | - | - | the name of the server that holds the lease |
| `kernel.jobs` | `park_reason` | operational | clear | - | - | why a job was parked, in the kernel words |
| `kernel.jobs` | `created_at` | operational | clear | - | - | - |
| `kernel.jobs` | `updated_at` | operational | clear | - | - | - |
| `kernel.jobs` | `payload_sealed` | customer-content | sealed | giving the handler what it needs to run | `row-lifetime` | sealed under the Organization key with the job id as the row |
| `kernel.jobs` | `last_error_sealed` | customer-content | sealed | telling an operator why the last run failed | `row-lifetime` | the text of the error of a handler, which may hold the customer content it was working on |
| `kernel.jobs` | `holds` | operational | clear | - | - | - |
| `kernel.jobs` | `first_held_at` | operational | clear | - | - | - |
| `kernel.jobs` | `hold_reason` | operational | clear | - | - | why a job is held back, one of the kernel words |
| `kernel.jobs` | `needs` | operational | clear | - | - | what the job needs of the server that runs it, as the number of its name |
| `kernel.member_invitations` | `org_id` | operational | clear | - | - | - |
| `kernel.member_invitations` | `id` | operational | clear | - | - | - |
| `kernel.member_invitations` | `role` | operational | clear | - | - | - |
| `kernel.member_invitations` | `name_sealed` | personal | sealed | telling the open invitations of an Organization apart, and the name the new member starts with | `row-lifetime` | what the inviter typed |
| `kernel.member_invitations` | `verifier_sealed` | secret | sealed | checking the secret of an invitation link | `row-lifetime` | the SHA-256 of the secret, sealed under the Organization key with the row id as the row |
| `kernel.member_invitations` | `invited_by` | operational | clear | - | - | the member who made the invitation, a random id |
| `kernel.member_invitations` | `created_at` | operational | clear | - | - | - |
| `kernel.member_invitations` | `expires_at` | operational | clear | - | - | - |
| `kernel.member_names` | `org_id` | operational | clear | - | - | - |
| `kernel.member_names` | `id` | operational | clear | - | - | the id of the member, random and of this Organization only |
| `kernel.member_names` | `name_sealed` | personal | sealed | the name the members of the Organization know the member by, and who an id in the audit trail was | `row-lifetime` | typed by the inviter or by the member |
| `kernel.member_names` | `left_at` | operational | clear | - | - | when the member was removed, unset while they are one: the name goes 365 days later |
| `kernel.members` | `org_id` | operational | clear | - | - | - |
| `kernel.members` | `id` | operational | clear | - | - | a random id of the member in this Organization only: the person has another in each Organization |
| `kernel.members` | `role` | operational | clear | - | - | - |
| `kernel.members` | `state` | operational | clear | - | - | - |
| `kernel.members` | `origin` | operational | clear | - | - | - |
| `kernel.members` | `joined_at` | operational | clear | - | - | - |
| `kernel.memberships` | `person_id` | operational | clear | - | - | a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.memberships` | `organization_id` | operational | clear | - | - | - |
| `kernel.memberships` | `member_id` | operational | clear | - | - | - |
| `kernel.memberships` | `created_at` | operational | clear | - | - | - |
| `kernel.module_settings` | `org_id` | operational | clear | - | - | - |
| `kernel.module_settings` | `id` | operational | clear | - | - | - |
| `kernel.module_settings` | `module` | operational | clear | - | - | - |
| `kernel.module_settings` | `name` | operational | clear | - | - | - |
| `kernel.module_settings` | `value` | operational | clear | - | - | only settings of the operational and public classes have values here |
| `kernel.module_settings` | `created_at` | operational | clear | - | - | - |
| `kernel.module_settings` | `updated_at` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `id` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `operator_id` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `credential` | operational | clear | - | - | the credential id: the random handle the authenticator gave the key, meaningful to this installation only |
| `kernel.operator_passkeys` | `public_key` | public | clear | - | - | a public key in COSE form |
| `kernel.operator_passkeys` | `algorithm` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `sign_count` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `aaguid` | operational | clear | - | - | the model of authenticator as it said, never verified (attestation none) |
| `kernel.operator_passkeys` | `is_backup_eligible` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `is_backed_up` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `created_at` | operational | clear | - | - | - |
| `kernel.operator_passkeys` | `last_used_at` | operational | clear | - | - | - |
| `kernel.operators` | `id` | operational | clear | - | - | a random id the identity part gives the operator, never a name or an address |
| `kernel.operators` | `state` | operational | clear | - | - | - |
| `kernel.operators` | `origin` | operational | clear | - | - | - |
| `kernel.operators` | `handle_sealed` | personal | sealed | the user handle a passkey carries for its operator, to match a sign-in to the operator | `row-lifetime` | - |
| `kernel.operators` | `created_at` | operational | clear | - | - | - |
| `kernel.org_keys` | `org_id` | operational | clear | - | - | - |
| `kernel.org_keys` | `id` | operational | clear | - | - | - |
| `kernel.org_keys` | `purpose` | operational | clear | - | - | - |
| `kernel.org_keys` | `version` | operational | clear | - | - | - |
| `kernel.org_keys` | `state` | operational | clear | - | - | - |
| `kernel.org_keys` | `kek_ref` | operational | clear | - | - | the name of a key-encryption key at the key service, which holds the key itself |
| `kernel.org_keys` | `key_wrapped` | secret | wrapped | - | - | - |
| `kernel.org_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.org_keys` | `rewrapped_at` | operational | clear | - | - | - |
| `kernel.org_keys` | `retired_at` | operational | clear | - | - | - |
| `kernel.org_notices` | `id` | operational | clear | - | - | - |
| `kernel.org_notices` | `organization_id` | operational | clear | - | - | - |
| `kernel.org_notices` | `kind` | operational | clear | - | - | - |
| `kernel.org_notices` | `target_kind` | operational | clear | - | - | - |
| `kernel.org_notices` | `target_id` | operational | clear | - | - | the Organization, or a member by that Organization member id only |
| `kernel.org_notices` | `actor_kind` | operational | clear | - | - | - |
| `kernel.org_notices` | `actor_ref` | operational | clear | - | - | the operator who acted, as the trail names them |
| `kernel.org_notices` | `facts` | operational | clear | - | - | ids, kinds and reasons from closed lists only |
| `kernel.org_notices` | `created_at` | operational | clear | - | - | the time of the change |
| `kernel.org_notices` | `tries` | operational | clear | - | - | the deliveries that failed |
| `kernel.org_notices` | `parked_at` | operational | clear | - | - | set when the notice failed too often to be tried again, and kept until an operator acts |
| `kernel.organization_create_keys` | `id` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `idem_key` | operational | clear | - | - | a random key the caller made up for the request |
| `kernel.organization_create_keys` | `organization_id` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `slug` | operational | clear | - | - | the Organization address, as in kernel.organizations |
| `kernel.organization_create_keys` | `expires_at` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.organization_create_keys` | `principal_ref` | personal | ref | telling one caller from another in a retried request | `1d` | the uuid the identity part gives the caller, never a name or an address |
| `kernel.organization_limits` | `org_id` | operational | clear | - | - | - |
| `kernel.organization_limits` | `id` | operational | clear | - | - | - |
| `kernel.organization_limits` | `limit_key` | operational | clear | - | - | - |
| `kernel.organization_limits` | `amount` | operational | clear | - | - | - |
| `kernel.organization_limits` | `created_at` | operational | clear | - | - | - |
| `kernel.organization_limits` | `updated_at` | operational | clear | - | - | - |
| `kernel.organization_profiles` | `org_id` | operational | clear | - | - | - |
| `kernel.organization_profiles` | `id` | operational | clear | - | - | - |
| `kernel.organization_profiles` | `name_sealed` | customer-content | sealed | showing the Organization to its members | `org-lifetime` | the display name the customer chose |
| `kernel.organization_profiles` | `updated_at` | operational | clear | - | - | - |
| `kernel.organizations` | `id` | operational | clear | - | - | - |
| `kernel.organizations` | `slug` | operational | clear | - | - | the Organization address, which appears in URLs |
| `kernel.organizations` | `state` | operational | clear | - | - | - |
| `kernel.organizations` | `previous_state` | operational | clear | - | - | - |
| `kernel.organizations` | `home_cell` | operational | clear | - | - | - |
| `kernel.organizations` | `created_at` | operational | clear | - | - | - |
| `kernel.organizations` | `updated_at` | operational | clear | - | - | - |
| `kernel.organizations` | `erasers` | operational | clear | - | - | the names of the participants of a deletion, written with its start |
| `kernel.peer_keys` | `id` | operational | clear | - | - | - |
| `kernel.peer_keys` | `version` | operational | clear | - | - | - |
| `kernel.peer_keys` | `state` | operational | clear | - | - | - |
| `kernel.peer_keys` | `kek_ref` | operational | clear | - | - | the name of a key-encryption key at the key service, which holds the key itself |
| `kernel.peer_keys` | `key_wrapped` | secret | wrapped | - | - | - |
| `kernel.peer_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.peer_keys` | `retired_at` | operational | clear | - | - | - |
| `kernel.people` | `id` | operational | clear | - | - | a pseudonymous reference to a person: a random id the identity part gives the person, never a name or an address, and never shown to an Organization: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.people` | `state` | operational | clear | - | - | - |
| `kernel.people` | `handle_sealed` | personal | sealed | the user handle a passkey carries for its person, to match a sign-in to the person | `row-lifetime` | - |
| `kernel.people` | `created_at` | operational | clear | - | - | - |
| `kernel.people` | `unattached_at` | operational | clear | - | - | when the person was left a member of no Organization, after which the person and their passkeys, sessions and codes are removed in a day |
| `kernel.people` | `recovered_at` | operational | clear | - | - | when the person was last recovered with a code of the host: an account linked before then signs in no more |
| `kernel.person_ceremonies` | `id` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `kind` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `challenge` | operational | clear | - | - | random bytes sent to the browser to be signed, which sign nothing by themselves |
| `kernel.person_ceremonies` | `binding_sealed` | secret | sealed | binding a ceremony to the browser that started it | `1d` | the SHA-256 of the cookie of the ceremony, sealed with the row id as the row |
| `kernel.person_ceremonies` | `handle_sealed` | personal | sealed | the user handle a passkey being registered is made for, until the registration ends | `1d` | - |
| `kernel.person_ceremonies` | `session_id` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `organization_id` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `invitation_id` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `code_id` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `expires_at` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `used_at` | operational | clear | - | - | - |
| `kernel.person_ceremonies` | `created_at` | operational | clear | - | - | - |
| `kernel.person_codes` | `id` | operational | clear | - | - | - |
| `kernel.person_codes` | `person_id` | operational | clear | - | - | a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.person_codes` | `organization_id` | operational | clear | - | - | the Organization the person signs in to once recovered |
| `kernel.person_codes` | `verifier_sealed` | secret | sealed | checking a code the host issued | `1d` | the SHA-256 of the code, sealed with the row id as the row |
| `kernel.person_codes` | `live` | operational | clear | - | - | - |
| `kernel.person_codes` | `attempts` | operational | clear | - | - | - |
| `kernel.person_codes` | `expires_at` | operational | clear | - | - | - |
| `kernel.person_codes` | `used_at` | operational | clear | - | - | - |
| `kernel.person_codes` | `voided_at` | operational | clear | - | - | - |
| `kernel.person_codes` | `reason` | operational | clear | - | - | one of a closed list |
| `kernel.person_codes` | `note_sealed` | personal | sealed | why the host recovered a person, in the words of the host operator | `1d` | sealed under the directory key with the row id as the row |
| `kernel.person_codes` | `created_at` | operational | clear | - | - | - |
| `kernel.person_feed` | `id` | operational | clear | - | - | - |
| `kernel.person_feed` | `txn_at` | operational | clear | - | - | - |
| `kernel.person_feed` | `txid` | operational | clear | - | - | - |
| `kernel.person_feed` | `kind` | operational | clear | - | - | - |
| `kernel.person_feed` | `session_id` | operational | clear | - | - | - |
| `kernel.person_feed` | `person_id` | operational | clear | - | - | a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.person_feed` | `organization_id` | operational | clear | - | - | - |
| `kernel.person_feed` | `member_id` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `id` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `person_id` | operational | clear | - | - | a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.person_passkeys` | `credential` | operational | clear | - | - | the credential id: the random handle the authenticator gave the key, meaningful to this installation only |
| `kernel.person_passkeys` | `public_key` | public | clear | - | - | a public key in COSE form |
| `kernel.person_passkeys` | `algorithm` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `sign_count` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `aaguid` | operational | clear | - | - | the model of authenticator as it said, never verified (attestation none) |
| `kernel.person_passkeys` | `is_backup_eligible` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `is_backed_up` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `created_at` | operational | clear | - | - | - |
| `kernel.person_passkeys` | `last_used_at` | operational | clear | - | - | - |
| `kernel.person_sessions` | `id` | operational | clear | - | - | - |
| `kernel.person_sessions` | `person_id` | operational | clear | - | - | a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.person_sessions` | `organization_id` | operational | clear | - | - | - |
| `kernel.person_sessions` | `member_id` | operational | clear | - | - | - |
| `kernel.person_sessions` | `verifier_sealed` | secret | sealed | checking the secret of a session cookie | `1d` | the SHA-256 of the secret, sealed with the row id as the row |
| `kernel.person_sessions` | `authenticated_at` | operational | clear | - | - | - |
| `kernel.person_sessions` | `created_at` | operational | clear | - | - | - |
| `kernel.person_sessions` | `expires_at` | operational | clear | - | - | - |
| `kernel.person_sessions` | `last_seen_at` | operational | clear | - | - | - |
| `kernel.person_sessions` | `ended_at` | operational | clear | - | - | - |
| `kernel.person_sessions` | `end_reason` | operational | clear | - | - | - |
| `kernel.person_sessions` | `connection_id` | operational | clear | - | - | the provider connection the session came through, unset for a session a passkey started |
| `kernel.person_sessions` | `proved_by` | operational | clear | - | - | how the person last proved who they are: passkey, or provider for the word of the connection the session came through |
| `kernel.person_ssh_keys` | `id` | operational | clear | - | - | - |
| `kernel.person_ssh_keys` | `person_id` | operational | clear | - | - | a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address |
| `kernel.person_ssh_keys` | `name` | operational | clear | - | - | what the person called the key to tell their computers apart, such as the computer it is on, and a name for a computer is all it is asked for |
| `kernel.person_ssh_keys` | `key_type` | operational | clear | - | - | - |
| `kernel.person_ssh_keys` | `key_sha256` | public | clear | - | - | the SHA256 hash that names the key, the fingerprint ssh-keygen shows, of the public key, which is public too, unique among all keys of the installation |
| `kernel.person_ssh_keys` | `public_key` | public | clear | - | - | the public key in the OpenSSH format |
| `kernel.person_ssh_keys` | `created_at` | operational | clear | - | - | - |
| `kernel.person_ssh_keys` | `last_used_at` | operational | clear | - | - | when the key last signed in, kept to the hour |
| `kernel.project_aliases` | `org_id` | operational | clear | - | - | - |
| `kernel.project_aliases` | `id` | operational | clear | - | - | - |
| `kernel.project_aliases` | `path` | operational | clear | - | - | an old address, as the bytes of its text |
| `kernel.project_aliases` | `project_id` | operational | clear | - | - | - |
| `kernel.project_aliases` | `created_at` | operational | clear | - | - | - |
| `kernel.project_hook_marks` | `org_id` | operational | clear | - | - | - |
| `kernel.project_hook_marks` | `id` | operational | clear | - | - | derived from the Organization and the module |
| `kernel.project_hook_marks` | `module` | operational | clear | - | - | the name of a module |
| `kernel.project_hook_marks` | `after_id` | operational | clear | - | - | the id of the last Project the module was told of, in the order of ids |
| `kernel.project_hook_marks` | `is_done` | operational | clear | - | - | - |
| `kernel.project_hook_marks` | `began_at` | operational | clear | - | - | when the catch-up of the module began: the second look reads the Projects made or changed since |
| `kernel.project_hook_marks` | `settled_at` | operational | clear | - | - | when the second look at the Projects made since the catch-up began was done |
| `kernel.project_hook_marks` | `updated_at` | operational | clear | - | - | - |
| `kernel.project_settings` | `org_id` | operational | clear | - | - | - |
| `kernel.project_settings` | `id` | operational | clear | - | - | - |
| `kernel.project_settings` | `max_depth` | operational | clear | - | - | - |
| `kernel.project_settings` | `allow_public` | operational | clear | - | - | whether a resource may be made readable by anyone: when false a public resource is read as visible to the Organization |
| `kernel.project_settings` | `version` | operational | clear | - | - | - |
| `kernel.project_settings` | `updated_at` | operational | clear | - | - | - |
| `kernel.projects` | `org_id` | operational | clear | - | - | - |
| `kernel.projects` | `id` | operational | clear | - | - | - |
| `kernel.projects` | `parent_id` | operational | clear | - | - | - |
| `kernel.projects` | `name` | operational | clear | - | - | an address in the grammar of a slug, shown in listings as the slug of an Organization is: not a display name |
| `kernel.projects` | `path` | operational | clear | - | - | the names from the top joined by a slash, as the bytes of the text, so a range is the order of bytes |
| `kernel.projects` | `ancestors` | operational | clear | - | - | the ids from the top Project down to this one |
| `kernel.projects` | `depth` | operational | clear | - | - | - |
| `kernel.projects` | `is_default` | operational | clear | - | - | - |
| `kernel.projects` | `state` | operational | clear | - | - | - |
| `kernel.projects` | `version` | operational | clear | - | - | - |
| `kernel.projects` | `created_at` | operational | clear | - | - | - |
| `kernel.projects` | `updated_at` | operational | clear | - | - | - |
| `kernel.projects` | `archived_at` | operational | clear | - | - | - |
| `kernel.record_entries` | `org_id` | operational | clear | - | - | - |
| `kernel.record_entries` | `id` | operational | clear | - | - | - |
| `kernel.record_entries` | `txn_at` | operational | clear | - | - | - |
| `kernel.record_entries` | `happened_at` | operational | clear | - | - | - |
| `kernel.record_entries` | `topic` | operational | clear | - | - | a kind from the catalog the parts declare |
| `kernel.record_entries` | `outcome` | operational | clear | - | - | - |
| `kernel.record_entries` | `actor_kind` | operational | clear | - | - | - |
| `kernel.record_entries` | `actor_ref` | personal | ref | saying who acted | `org-lifetime` | the uuid the identity part gives the actor, never a name or an address |
| `kernel.record_entries` | `on_behalf_ref` | personal | ref | saying for whom the actor acted | `org-lifetime` | the uuid the identity part gives the person, never a name or an address |
| `kernel.record_entries` | `via` | operational | clear | - | - | - |
| `kernel.record_entries` | `token_ref` | personal | ref | saying which credential of the actor was used | `org-lifetime` | the id of a credential, never the credential |
| `kernel.record_entries` | `operation` | operational | clear | - | - | the name of an operation of the API, from the code |
| `kernel.record_entries` | `request` | operational | clear | - | - | the id of the request, made by the server |
| `kernel.record_entries` | `target_topic` | operational | clear | - | - | - |
| `kernel.record_entries` | `target_id` | operational | clear | - | - | - |
| `kernel.record_entries` | `scope_item_id` | operational | clear | - | - | - |
| `kernel.record_entries` | `change_id` | operational | clear | - | - | - |
| `kernel.record_entries` | `decision_id` | operational | clear | - | - | - |
| `kernel.record_entries` | `facts` | operational | clear | - | - | only the facts the kind declares, a personal or customer value is a private field, sealed in record_private |
| `kernel.record_entries` | `private_commit` | operational | clear | - | - | a sum over the sealed side row so the entry sum covers it, empty until the sealing part exists |
| `kernel.record_entries` | `entry_sum` | operational | clear | - | - | - |
| `kernel.record_entries` | `delegation_ref` | operational | clear | - | - | the delegation the act was made by, when it was |
| `kernel.record_private` | `org_id` | operational | clear | - | - | - |
| `kernel.record_private` | `id` | operational | clear | - | - | - |
| `kernel.record_private` | `txn_at` | operational | clear | - | - | - |
| `kernel.record_private` | `subject_ref` | personal | ref | finding the private fields about one person to erase them | `org-lifetime` | - |
| `kernel.record_private` | `fields_sealed` | personal | sealed | the personal and customer fields of an entry | `org-lifetime` | sealed under the key of the Organization |
| `kernel.reserved_slugs` | `id` | operational | clear | - | - | - |
| `kernel.reserved_slugs` | `word` | operational | clear | - | - | - |
| `kernel.reserved_slugs` | `reason` | operational | clear | - | - | why a word is reserved, written by the operator |
| `kernel.reserved_slugs` | `added_at` | operational | clear | - | - | - |
| `kernel.resource_days` | `org_id` | operational | clear | - | - | - |
| `kernel.resource_days` | `id` | operational | clear | - | - | - |
| `kernel.resource_days` | `resource_id` | operational | clear | - | - | - |
| `kernel.resource_days` | `day` | operational | clear | - | - | the day in UTC, as days since 1970-01-01 |
| `kernel.resource_days` | `runs` | operational | clear | - | - | - |
| `kernel.resource_days` | `failed` | operational | clear | - | - | - |
| `kernel.resource_reports` | `org_id` | operational | clear | - | - | - |
| `kernel.resource_reports` | `id` | operational | clear | - | - | ordered by the time it was made |
| `kernel.resource_reports` | `resource_id` | operational | clear | - | - | - |
| `kernel.resource_reports` | `run_id` | operational | clear | - | - | the id the module gives the run |
| `kernel.resource_reports` | `run_number` | operational | clear | - | - | - |
| `kernel.resource_reports` | `status` | operational | clear | - | - | empty while the run goes on |
| `kernel.resource_reports` | `is_on_default` | operational | clear | - | - | whether it ran at the default branch |
| `kernel.resource_reports` | `is_tolerated` | operational | clear | - | - | whether a step failed that the run goes on after |
| `kernel.resource_reports` | `reported_at` | operational | clear | - | - | - |
| `kernel.resource_work` | `org_id` | operational | clear | - | - | - |
| `kernel.resource_work` | `id` | operational | clear | - | - | the id of the resource |
| `kernel.resource_work` | `last_run_id` | operational | clear | - | - | - |
| `kernel.resource_work` | `last_run_number` | operational | clear | - | - | - |
| `kernel.resource_work` | `last_run_status` | operational | clear | - | - | - |
| `kernel.resource_work` | `last_run_at` | operational | clear | - | - | - |
| `kernel.resource_work` | `decided_number` | operational | clear | - | - | the number of the run that last said whether it is failing |
| `kernel.resource_work` | `is_failing` | operational | clear | - | - | - |
| `kernel.resource_work` | `has_tolerated` | operational | clear | - | - | - |
| `kernel.resources` | `org_id` | operational | clear | - | - | - |
| `kernel.resources` | `id` | operational | clear | - | - | the id the module gives the resource |
| `kernel.resources` | `kind_name` | operational | clear | - | - | - |
| `kernel.resources` | `project_id` | operational | clear | - | - | - |
| `kernel.resources` | `visibility` | operational | clear | - | - | - |
| `kernel.resources` | `created_at` | operational | clear | - | - | - |
| `kernel.resources` | `updated_at` | operational | clear | - | - | - |
| `kernel.resources` | `follows_id` | operational | clear | - | - | the id of the resource this one follows, none when it follows nothing |
| `kernel.resources` | `follow_stopped_at` | operational | clear | - | - | when a person moved it elsewhere than the one it follows, none while it goes where that one is moved |
| `kernel.resources` | `hidden_at` | operational | clear | - | - | when the module left it out of its own lists, and so a Project list does, none while it is in them |
| `kernel.role_join_codes` | `id` | operational | clear | - | - | the id the code text carries: a code is found by it, never by its secret |
| `kernel.role_join_codes` | `server_id` | operational | clear | - | - | - |
| `kernel.role_join_codes` | `verifier_sealed` | secret | sealed | checking the secret of a join code | `row-lifetime` | the SHA-256 of the secret, sealed under the installation key for a platform-run server or the owning Organization key for a customer-run one, with the row id as the row |
| `kernel.role_join_codes` | `uses` | operational | clear | - | - | how many replicas the code may enroll |
| `kernel.role_join_codes` | `uses_left` | operational | clear | - | - | - |
| `kernel.role_join_codes` | `created_at` | operational | clear | - | - | - |
| `kernel.role_join_codes` | `expires_at` | operational | clear | - | - | - |
| `kernel.role_join_codes` | `voided_at` | operational | clear | - | - | - |
| `kernel.role_join_codes` | `issued_by_kind` | operational | clear | - | - | the kind of actor that issued the code: a person, a service or an agent of the owning Organization, the operator of the installation or the system, for a server that runs in the same process |
| `kernel.role_join_codes` | `issued_by` | operational | clear | - | - | - |
| `kernel.role_old_key_uses` | `replica_id` | operational | clear | - | - | - |
| `kernel.role_old_key_uses` | `key_version` | operational | clear | - | - | the version of the key that was left, so a count of an earlier rotation starts again |
| `kernel.role_old_key_uses` | `uses` | operational | clear | - | - | - |
| `kernel.role_old_key_uses` | `last_used_at` | operational | clear | - | - | - |
| `kernel.role_replicas` | `id` | operational | clear | - | - | - |
| `kernel.role_replicas` | `server_id` | operational | clear | - | - | - |
| `kernel.role_replicas` | `public_key` | operational | clear | - | - | the public key from which the confirmation fingerprint is derived |
| `kernel.role_replicas` | `key_version` | operational | clear | - | - | - |
| `kernel.role_replicas` | `key_expires_at` | operational | clear | - | - | - |
| `kernel.role_replicas` | `state` | operational | clear | - | - | - |
| `kernel.role_replicas` | `versions` | operational | clear | - | - | the protocol versions the replica advertised at join, each a role name and a major and minor number |
| `kernel.role_replicas` | `version` | operational | clear | - | - | the number of changes of the row, so a change is made only to the row that was read |
| `kernel.role_replicas` | `created_at` | operational | clear | - | - | - |
| `kernel.role_replicas` | `updated_at` | operational | clear | - | - | - |
| `kernel.role_replicas` | `confirmed_at` | operational | clear | - | - | - |
| `kernel.role_replicas` | `confirmed_by_kind` | operational | clear | - | - | person for a member of the owning Organization, operator for the operator of the installation and system for the host of a server that runs in the same process |
| `kernel.role_replicas` | `confirmed_by` | operational | clear | - | - | the member or operator who confirmed the fingerprint of the key |
| `kernel.role_replicas` | `revoked_at` | operational | clear | - | - | - |
| `kernel.role_replicas` | `revoke_reason` | operational | clear | - | - | - |
| `kernel.role_replicas` | `previous_public_key` | operational | clear | - | - | the public key before the last rotation, so a use of it is seen: it proves a signature and lets nobody in |
| `kernel.role_replicas` | `previous_key_version` | operational | clear | - | - | - |
| `kernel.role_replicas` | `previous_key_used_at` | operational | clear | - | - | when a use of the previous key was first seen and recorded, once for each rotation |
| `kernel.role_replicas` | `rotated_at` | operational | clear | - | - | when the key was last rotated: a call of the previous key signed before it is the replica own, and one signed after it is not |
| `kernel.role_seen` | `replica_id` | operational | clear | - | - | - |
| `kernel.role_seen` | `seen_at` | operational | clear | - | - | - |
| `kernel.role_servers` | `id` | operational | clear | - | - | - |
| `kernel.role_servers` | `role` | operational | clear | - | - | the name of the role the server does, such as devices |
| `kernel.role_servers` | `name` | operational | clear | - | - | a short address, not a display name |
| `kernel.role_servers` | `run_by` | operational | clear | - | - | platform for a server the operator runs and customer for one an Organization runs |
| `kernel.role_servers` | `owner_org_id` | operational | clear | - | - | the Organization that owns a customer-run server and none for a platform-run one, a plain id with no foreign key so the record outlives the Organization until its erasure is verified |
| `kernel.role_servers` | `state` | operational | clear | - | - | enrollment readiness, not reachability |
| `kernel.role_servers` | `grant_version` | operational | clear | - | - | the counter for invalidating older grants |
| `kernel.role_servers` | `version` | operational | clear | - | - | the number of changes of the row, so a change is made only to the row that was read |
| `kernel.role_servers` | `created_at` | operational | clear | - | - | - |
| `kernel.role_servers` | `updated_at` | operational | clear | - | - | - |
| `kernel.role_servers` | `revoked_at` | operational | clear | - | - | - |
| `kernel.role_servers` | `revoke_reason` | operational | clear | - | - | revoked by a person with the right, or the end of the owning Organization |
| `kernel.schema_migrations` | `id` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `source` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `version` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `name` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `checksum` | operational | clear | - | - | a SHA-256 of the text of a migration file, which is public code |
| `kernel.schema_migrations` | `is_transactional` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `applied_at` | operational | clear | - | - | - |
| `kernel.schema_migrations` | `duration_ms` | operational | clear | - | - | - |
| `kernel.service_accounts` | `org_id` | operational | clear | - | - | - |
| `kernel.service_accounts` | `id` | operational | clear | - | - | - |
| `kernel.service_accounts` | `kind` | operational | clear | - | - | - |
| `kernel.service_accounts` | `name` | operational | clear | - | - | an address of lower-case letters, digits and dashes, chosen by the Organization for a program, never a person |
| `kernel.service_accounts` | `role` | operational | clear | - | - | the built-in role that is the most a token of the account can hold |
| `kernel.service_accounts` | `state` | operational | clear | - | - | - |
| `kernel.service_accounts` | `created_at` | operational | clear | - | - | - |
| `kernel.service_accounts` | `disabled_at` | operational | clear | - | - | - |
| `kernel.service_accounts` | `created_by` | operational | clear | - | - | the member who made the account, a random id, unset when that was not recorded |
| `kernel.sessions` | `id` | operational | clear | - | - | - |
| `kernel.sessions` | `operator_id` | operational | clear | - | - | - |
| `kernel.sessions` | `verifier_sealed` | secret | sealed | checking the secret of a session cookie | `1d` | the SHA-256 of the secret, sealed with the row id as the row |
| `kernel.sessions` | `authenticated_at` | operational | clear | - | - | - |
| `kernel.sessions` | `created_at` | operational | clear | - | - | - |
| `kernel.sessions` | `expires_at` | operational | clear | - | - | - |
| `kernel.sessions` | `last_seen_at` | operational | clear | - | - | - |
| `kernel.sessions` | `ended_at` | operational | clear | - | - | - |
| `kernel.sessions` | `end_reason` | operational | clear | - | - | - |
| `kernel.station_claim_assertions` | `org_id` | operational | clear | - | - | - |
| `kernel.station_claim_assertions` | `id` | operational | clear | - | - | a name-based id of the Station, its key version and the id the Station gave the assertion, never the assertion |
| `kernel.station_claim_assertions` | `expires_at` | operational | clear | - | - | the end of the assertion plus the clock skew |
| `kernel.station_items` | `org_id` | operational | clear | - | - | - |
| `kernel.station_items` | `id` | operational | clear | - | - | - |
| `kernel.station_items` | `pool_id` | operational | clear | - | - | - |
| `kernel.station_items` | `topic` | operational | clear | - | - | what the work is, a code the code that queues the item declares |
| `kernel.station_items` | `subject` | operational | clear | - | - | the id of a row of the code that queued the item |
| `kernel.station_items` | `labels` | operational | clear | - | - | the capability labels a Station must have to claim the item |
| `kernel.station_items` | `state` | operational | clear | - | - | - |
| `kernel.station_items` | `due_at` | operational | clear | - | - | - |
| `kernel.station_items` | `fence` | operational | clear | - | - | - |
| `kernel.station_items` | `station_id` | operational | clear | - | - | - |
| `kernel.station_items` | `lease_expires_at` | operational | clear | - | - | - |
| `kernel.station_items` | `attempts` | operational | clear | - | - | - |
| `kernel.station_items` | `max_attempts` | operational | clear | - | - | - |
| `kernel.station_items` | `outcome` | operational | clear | - | - | - |
| `kernel.station_items` | `result_code` | operational | clear | - | - | a machine code the Station reports, never text it read |
| `kernel.station_items` | `created_at` | operational | clear | - | - | - |
| `kernel.station_items` | `finished_at` | operational | clear | - | - | - |
| `kernel.station_items` | `lost_notified_at` | operational | clear | - | - | - |
| `kernel.station_items` | `begun_at` | operational | clear | - | - | - |
| `kernel.station_items` | `stopped_at` | operational | clear | - | - | when the Station that works on the item was asked to stop it |
| `kernel.station_items` | `hold_ms` | operational | clear | - | - | the length of the lease from the first renewal after the item was begun, when it is not the length every item has |
| `kernel.station_items` | `renewed_at` | operational | clear | - | - | when the lease was given last, which is when the Station was last heard of about the item |
| `kernel.station_items` | `claimed_start` | operational | clear | - | - | the id of the run of the Station program that claimed the item, null in a row an earlier build wrote, so that the word that an earlier run ended does not reach what a later one works on |
| `kernel.station_join_codes` | `org_id` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `id` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `pool_id` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `verifier_sealed` | secret | sealed | checking the secret of a join code | `row-lifetime` | the SHA-256 of the secret, sealed under the Organization key with the row id as the row |
| `kernel.station_join_codes` | `labels` | operational | clear | - | - | capability labels of lower-case letters, digits, dots, underscores, dashes and equals signs, chosen by the Organization |
| `kernel.station_join_codes` | `uses_left` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `expires_at` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `voided_at` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `created_at` | operational | clear | - | - | - |
| `kernel.station_join_codes` | `created_by` | operational | clear | - | - | the member who issued the code, a random id, unset when that was not recorded |
| `kernel.station_join_codes` | `delegation_id` | operational | clear | - | - | the delegation the code was made by, when it was |
| `kernel.station_objects` | `org_id` | operational | clear | - | - | - |
| `kernel.station_objects` | `id` | operational | clear | - | - | the id of the stored object: the growing object or the upload |
| `kernel.station_objects` | `item_id` | operational | clear | - | - | - |
| `kernel.station_objects` | `name` | operational | clear | - | - | a code the module declares for the kind of item, never text a Station chose |
| `kernel.station_objects` | `fence` | operational | clear | - | - | - |
| `kernel.station_objects` | `is_growing` | operational | clear | - | - | - |
| `kernel.station_objects` | `lease_token` | operational | clear | - | - | the token of the lease of the growing object, which the kernel writes it under, zero for an object sent whole |
| `kernel.station_objects` | `created_at` | operational | clear | - | - | - |
| `kernel.station_pools` | `org_id` | operational | clear | - | - | - |
| `kernel.station_pools` | `id` | operational | clear | - | - | - |
| `kernel.station_pools` | `name` | operational | clear | - | - | an address of lower-case letters, digits and dashes, like an Organization slug |
| `kernel.station_pools` | `created_at` | operational | clear | - | - | - |
| `kernel.station_pools` | `created_by` | operational | clear | - | - | the member who made the pool, a random id, unset when that was not recorded |
| `kernel.station_pools` | `serves` | operational | clear | - | - | the ids of the resources whose work the pool takes, none meaning the ones that chose it as their own |
| `kernel.station_pools` | `serves_sources` | operational | clear | - | - | beside each id of serves, the address, repository link, file and default branch the pipeline had when it was listed |
| `kernel.station_pools` | `limited_at` | operational | clear | - | - | since when the pool takes only the work of what it lists, none while it takes that of the pipelines that chose it |
| `kernel.station_pools` | `serves_events` | operational | clear | - | - | codes of what may have started the work the pool takes, none meaning any |
| `kernel.station_pools` | `strict_steps_at` | operational | clear | - | - | since when the steps the pool takes run with nothing of root, none while they may install packages |
| `kernel.station_seen` | `org_id` | operational | clear | - | - | - |
| `kernel.station_seen` | `id` | operational | clear | - | - | the id of the Station |
| `kernel.station_seen` | `seen_at` | operational | clear | - | - | - |
| `kernel.stations` | `org_id` | operational | clear | - | - | - |
| `kernel.stations` | `id` | operational | clear | - | - | - |
| `kernel.stations` | `pool_id` | operational | clear | - | - | - |
| `kernel.stations` | `join_code_id` | operational | clear | - | - | the join code the Station joined with |
| `kernel.stations` | `public_key` | operational | clear | - | - | a public key: it proves a signature and lets nobody in |
| `kernel.stations` | `key_version` | operational | clear | - | - | - |
| `kernel.stations` | `labels` | operational | clear | - | - | capability labels of lower-case letters, digits, dots, underscores, dashes and equals signs, chosen by the Organization |
| `kernel.stations` | `joined_at` | operational | clear | - | - | - |
| `kernel.stations` | `rotated_at` | operational | clear | - | - | - |
| `kernel.stations` | `revoked_at` | operational | clear | - | - | - |
| `kernel.stations` | `created_by` | operational | clear | - | - | the member who issued the code the Station joined with, a random id, unset when that was not recorded |
| `kernel.storage_roots` | `id` | operational | clear | - | - | the id written into the marker of the root |
| `kernel.storage_roots` | `holds` | operational | clear | - | - | what the root holds, git or a blob placement |
| `kernel.storage_roots` | `holder` | operational | clear | - | - | the server or placement that keeps the disk |
| `kernel.storage_roots` | `has_data` | operational | clear | - | - | data was put on the root, so it is never empty again unless an operator says so |
| `kernel.storage_roots` | `created_at` | operational | clear | - | - | - |
| `kernel.storage_roots` | `adopted_at` | operational | clear | - | - | when an operator last made the database and the root agree |
| `kernel.token_feed` | `id` | operational | clear | - | - | - |
| `kernel.token_feed` | `txn_at` | operational | clear | - | - | - |
| `kernel.token_feed` | `txid` | operational | clear | - | - | - |
| `kernel.token_feed` | `kind` | operational | clear | - | - | - |
| `kernel.token_feed` | `organization_id` | operational | clear | - | - | - |
| `kernel.token_feed` | `token_id` | operational | clear | - | - | - |
| `kernel.token_feed` | `holder_id` | operational | clear | - | - | the id of a member or of a service account, which is no person |
| `kernel.token_use` | `org_id` | operational | clear | - | - | - |
| `kernel.token_use` | `id` | operational | clear | - | - | the id of the token |
| `kernel.token_use` | `used_at` | operational | clear | - | - | - |
| `kernel.token_use` | `uses_hour` | operational | clear | - | - | - |
| `kernel.token_use` | `hour_at` | operational | clear | - | - | - |
| `kernel.token_use` | `last_addr_sealed` | personal | sealed | showing where a token was last used | `row-lifetime` | the network address the last request came from, sealed under the Organization key with the row id as the row |
| `kernel.tokens` | `org_id` | operational | clear | - | - | - |
| `kernel.tokens` | `id` | operational | clear | - | - | the id the token text carries: a token is found by it, never by its secret |
| `kernel.tokens` | `holder_kind` | operational | clear | - | - | - |
| `kernel.tokens` | `holder_id` | operational | clear | - | - | the id of a member or of a service account of the same Organization, which holder_kind says |
| `kernel.tokens` | `scheme` | operational | clear | - | - | lwp for a token held by a member and lws for one held by a service account: the start of its text |
| `kernel.tokens` | `name` | operational | clear | - | - | what the maker called the token, so they can tell it from their others |
| `kernel.tokens` | `role` | operational | clear | - | - | the grant: the built-in role that is the most the token may do |
| `kernel.tokens` | `verifier_sealed` | secret | sealed | checking the secret of an API token | `row-lifetime` | the SHA-256 of the secret, sealed under the Organization key with the row id as the row |
| `kernel.tokens` | `created_at` | operational | clear | - | - | - |
| `kernel.tokens` | `expires_at` | operational | clear | - | - | - |
| `kernel.tokens` | `revoked_at` | operational | clear | - | - | - |
| `kernel.tokens` | `revoke_reason` | operational | clear | - | - | - |
| `kernel.tokens` | `created_by_kind` | operational | clear | - | - | - |
| `kernel.tokens` | `created_by` | operational | clear | - | - | the member who made the token, and none for a token the host made |
| `kernel.tokens` | `connection_id` | operational | clear | - | - | the provider connection a member had proved who they are through when they made the token, unset for one made after a passkey |
| `kernel.variable_changes` | `org_id` | operational | clear | - | - | - |
| `kernel.variable_changes` | `id` | operational | clear | - | - | - |
| `kernel.variable_changes` | `project_id` | operational | clear | - | - | - |
| `kernel.variable_changes` | `name` | operational | clear | - | - | - |
| `kernel.variable_changes` | `environment` | operational | clear | - | - | - |
| `kernel.variable_changes` | `action` | operational | clear | - | - | - |
| `kernel.variable_changes` | `value` | operational | clear | - | - | a variable value, never a secret |
| `kernel.variable_changes` | `is_locked` | operational | clear | - | - | - |
| `kernel.variable_changes` | `changed_at` | operational | clear | - | - | - |
| `kernel.variables` | `org_id` | operational | clear | - | - | - |
| `kernel.variables` | `id` | operational | clear | - | - | - |
| `kernel.variables` | `project_id` | operational | clear | - | - | - |
| `kernel.variables` | `name` | operational | clear | - | - | - |
| `kernel.variables` | `environment` | operational | clear | - | - | - |
| `kernel.variables` | `type_name` | operational | clear | - | - | - |
| `kernel.variables` | `value` | operational | clear | - | - | configuration that every member of the level reads: never a secret, and a value shaped like a credential is refused |
| `kernel.variables` | `description` | operational | clear | - | - | - |
| `kernel.variables` | `is_trusted_only` | operational | clear | - | - | - |
| `kernel.variables` | `is_locked` | operational | clear | - | - | - |
| `kernel.variables` | `version` | operational | clear | - | - | - |
| `kernel.variables` | `updated_at` | operational | clear | - | - | - |
| `ping.echoes` | `org_id` | operational | clear | - | - | - |
| `ping.echoes` | `id` | operational | clear | - | - | - |
| `ping.echoes` | `message_length` | operational | clear | - | - | the length of the message in characters, not the message |
| `ping.echoes` | `echoed_at` | operational | clear | - | - | - |
| `ping.station_echoes` | `org_id` | operational | clear | - | - | - |
| `ping.station_echoes` | `id` | operational | clear | - | - | - |
| `ping.station_echoes` | `pool_id` | operational | clear | - | - | - |
| `ping.station_echoes` | `state` | operational | clear | - | - | queued until a Station finishes it or it is canceled |
| `ping.station_echoes` | `result_code` | operational | clear | - | - | the result code the Station reported, never text it read |
| `ping.station_echoes` | `created_at` | operational | clear | - | - | - |
| `ping.station_echoes` | `finished_at` | operational | clear | - | - | - |
| `pipelines.artifacts` | `org_id` | operational | clear | - | - | - |
| `pipelines.artifacts` | `id` | operational | clear | - | - | - |
| `pipelines.artifacts` | `flight_id` | operational | clear | - | - | - |
| `pipelines.artifacts` | `attempt_id` | operational | clear | - | - | the attempt that kept the artifact |
| `pipelines.artifacts` | `step` | operational | clear | - | - | the name of the step, as the attempt names it |
| `pipelines.artifacts` | `attempt` | operational | clear | - | - | the number of the attempt |
| `pipelines.artifacts` | `name` | operational | clear | - | - | the name the definition gave the set of files |
| `pipelines.artifacts` | `object_id` | operational | clear | - | - | the stored object that holds the files |
| `pipelines.artifacts` | `files` | operational | clear | - | - | how many files the artifact holds |
| `pipelines.artifacts` | `bytes` | operational | clear | - | - | how many bytes the stored object holds, as the blob part counted them |
| `pipelines.artifacts` | `manifest` | operational | clear | - | - | the paths, sizes, SHA-256 and modes of the files, as the Station listed them |
| `pipelines.artifacts` | `created_at` | operational | clear | - | - | - |
| `pipelines.definition_files` | `org_id` | operational | clear | - | - | - |
| `pipelines.definition_files` | `id` | operational | clear | - | - | - |
| `pipelines.definition_files` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.definition_files` | `sha256` | operational | clear | - | - | the SHA-256 of the text |
| `pipelines.definition_files` | `body` | operational | clear | - | - | the text as it is in the repository: its steps and the names of its secrets, which hold their values elsewhere |
| `pipelines.definition_files` | `created_at` | operational | clear | - | - | when a Station read this text first |
| `pipelines.definitions` | `org_id` | operational | clear | - | - | - |
| `pipelines.definitions` | `id` | operational | clear | - | - | - |
| `pipelines.definitions` | `sha256` | operational | clear | - | - | the SHA-256 of the canonical JSON of the definition |
| `pipelines.definitions` | `body` | operational | clear | - | - | the canonical JSON of the definition: its steps and the references to its secrets, never a value |
| `pipelines.definitions` | `schema_version` | operational | clear | - | - | the version of the canonical form |
| `pipelines.definitions` | `created_at` | operational | clear | - | - | - |
| `pipelines.file_reads` | `org_id` | operational | clear | - | - | - |
| `pipelines.file_reads` | `id` | operational | clear | - | - | - |
| `pipelines.file_reads` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.file_reads` | `ref` | operational | clear | - | - | the branch, tag or commit to read the file at |
| `pipelines.file_reads` | `source` | operational | clear | - | - | where the file is read from, as in read_source of a Flight |
| `pipelines.file_reads` | `asked_by_kind` | operational | clear | - | - | the kind of the principal that asked |
| `pipelines.file_reads` | `asked_by` | operational | clear | - | - | the id of the principal that asked, of whose reads only some may wait at once |
| `pipelines.file_reads` | `status` | operational | clear | - | - | - |
| `pipelines.file_reads` | `item_id` | operational | clear | - | - | the work a Station of the pool takes |
| `pipelines.file_reads` | `code` | operational | clear | - | - | why the file could not be read |
| `pipelines.file_reads` | `problem` | operational | clear | - | - | the same in words |
| `pipelines.file_reads` | `revision` | operational | clear | - | - | the commit the file was read at |
| `pipelines.file_reads` | `ref_kind` | operational | clear | - | - | - |
| `pipelines.file_reads` | `file_id` | operational | clear | - | - | the text that was read |
| `pipelines.file_reads` | `created_at` | operational | clear | - | - | when it was asked for |
| `pipelines.file_reads` | `ended_at` | operational | clear | - | - | when a Station had read it, or it was given up |
| `pipelines.flight_counters` | `org_id` | operational | clear | - | - | - |
| `pipelines.flight_counters` | `id` | operational | clear | - | - | - |
| `pipelines.flight_counters` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.flight_counters` | `next_number` | operational | clear | - | - | the number of the next Flight, one more than the last one taken |
| `pipelines.flight_inputs` | `org_id` | operational | clear | - | - | - |
| `pipelines.flight_inputs` | `id` | operational | clear | - | - | the id of the Flight |
| `pipelines.flight_inputs` | `given` | operational | clear | - | - | the values a start gave for inputs: never a secret, and one shaped like a credential is refused |
| `pipelines.flight_inputs` | `resolved` | operational | clear | - | - | the value each declared input has, with where it came from: never a secret |
| `pipelines.flight_pulls` | `org_id` | operational | clear | - | - | - |
| `pipelines.flight_pulls` | `id` | operational | clear | - | - | - |
| `pipelines.flight_pulls` | `flight_id` | operational | clear | - | - | - |
| `pipelines.flight_pulls` | `repository_id` | operational | clear | - | - | the hosted repository of the pull request, which stays when the pipeline is linked to another |
| `pipelines.flight_pulls` | `number` | operational | clear | - | - | the number of the pull request in its repository |
| `pipelines.flight_pulls` | `head` | operational | clear | - | - | the commit of the pull request that was merged with its target to be tested |
| `pipelines.flight_pulls` | `base` | operational | clear | - | - | the commit of the target branch it was merged with |
| `pipelines.flight_pulls` | `target` | operational | clear | - | - | the name of the target branch |
| `pipelines.flight_pulls` | `test_order` | operational | clear | - | - | which merge to test of the pull request the Flight is of, a later one is higher |
| `pipelines.flight_pulls` | `is_proposed` | operational | clear | - | - | the definition is the one the pull request brings and not that of the target branch, so nothing rests on how the Flight ends |
| `pipelines.flights` | `org_id` | operational | clear | - | - | - |
| `pipelines.flights` | `id` | operational | clear | - | - | - |
| `pipelines.flights` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.flights` | `number` | operational | clear | - | - | the number of the Flight among those of its pipeline, from one, never reused |
| `pipelines.flights` | `status` | operational | clear | - | - | queued, running, succeeded, failed or canceled |
| `pipelines.flights` | `wait_reason` | operational | clear | - | - | a code that says why a queued Flight waits |
| `pipelines.flights` | `ref` | operational | clear | - | - | the branch, tag or commit the Flight was asked to run at, as given |
| `pipelines.flights` | `revision` | operational | clear | - | - | the commit the ref named when a Station read the definition |
| `pipelines.flights` | `definition_id` | operational | clear | - | - | the definition the Flight was planned from |
| `pipelines.flights` | `started_by_kind` | operational | clear | - | - | the kind of the principal that started the Flight |
| `pipelines.flights` | `started_by` | operational | clear | - | - | the id of the principal that started the Flight |
| `pipelines.flights` | `is_cancel_requested` | operational | clear | - | - | - |
| `pipelines.flights` | `cancel_reason` | operational | clear | - | - | why a cancel was asked for, in words of the member or a code of the platform |
| `pipelines.flights` | `deadline_at` | operational | clear | - | - | when the Flight is canceled if it has not finished |
| `pipelines.flights` | `version` | operational | clear | - | - | - |
| `pipelines.flights` | `created_at` | operational | clear | - | - | - |
| `pipelines.flights` | `started_at` | operational | clear | - | - | when the first step began |
| `pipelines.flights` | `finished_at` | operational | clear | - | - | - |
| `pipelines.flights` | `ref_kind` | operational | clear | - | - | what the ref named when a Station read the definition: branch, tag or commit |
| `pipelines.flights` | `cause` | operational | clear | - | - | a code that says why a Flight ended failed before any step ran, such as definition_invalid |
| `pipelines.flights` | `problems` | operational | clear | - | - | the problems of a definition that could not be planned, a JSON array of at most one hundred, with line and column, holding no value of any secret |
| `pipelines.flights` | `trigger_event` | operational | clear | - | - | the id of the push event that started the Flight, none for a Flight a person or a service started |
| `pipelines.flights` | `trigger_commit` | operational | clear | - | - | the commit a push moved the ref to, which the definition is read at |
| `pipelines.flights` | `trigger_ref_kind` | operational | clear | - | - | branch or tag, what the pushed ref is |
| `pipelines.flights` | `trigger_changed` | operational | clear | - | - | the paths the push changed, in order, or null when the server could not list them |
| `pipelines.flights` | `trigger_push` | operational | clear | - | - | the id of the push that started the Flight, the same for every ref of one push |
| `pipelines.flights` | `trigger_push_order` | operational | clear | - | - | the number the push was given in its Organization, which orders it against another push to the same ref |
| `pipelines.flights` | `plan_item_id` | operational | clear | - | - | the queue item that reads the definition of the Flight, empty for one an earlier build started |
| `pipelines.flights` | `cancel_requested_at` | operational | clear | - | - | when the cancel was asked for, the first time |
| `pipelines.flights` | `cancel_requested_by_kind` | operational | clear | - | - | the kind of the principal that asked for the cancel, system for a deadline |
| `pipelines.flights` | `cancel_requested_by` | operational | clear | - | - | the id of the principal that asked for the cancel |
| `pipelines.flights` | `cancel_cause` | operational | clear | - | - | a code for what the cancel is for, such as canceled or deadline, which the Flight ends with once its steps have stopped |
| `pipelines.flights` | `event` | operational | clear | - | - | push or manual, what started the Flight that this one repeats, empty when this one repeats none |
| `pipelines.flights` | `rerun_of` | operational | clear | - | - | the id of the Flight this one repeats, none for one that repeats none |
| `pipelines.flights` | `rerun_of_number` | operational | clear | - | - | the number of the Flight this one repeats |
| `pipelines.flights` | `secrets_withheld` | operational | clear | - | - | a code for why no step of the Flight is given a secret, decided when it was started |
| `pipelines.flights` | `replaced_by` | operational | clear | - | - | the id of the Flight of a newer push for which this one was canceled, none for any other |
| `pipelines.flights` | `replaced_by_number` | operational | clear | - | - | the number of the Flight for which this one was canceled |
| `pipelines.flights` | `allowed_failures` | operational | clear | - | - | how many steps failed in a Flight that went on without them, counted when it ended |
| `pipelines.flights` | `asked_at` | operational | clear | - | - | when what the Flight runs was first asked for: the push, or for a repeat the first of its family, empty for a Flight started by hand |
| `pipelines.flights` | `repeated_in_person_at` | operational | clear | - | - | when a signed-in person started this repeat, empty when a token or an agent did and for a Flight that repeats none |
| `pipelines.flights` | `failed_reads` | operational | clear | - | - | how many times a Station could not read the definition of the Flight because the Git server did not answer |
| `pipelines.flights` | `clean_up_ends_at` | operational | clear | - | - | until when the steps of a canceled Flight that run always may run, none for one that was not canceled |
| `pipelines.flights` | `read_source` | operational | clear | - | - | where the definition was read from: address, repository link, file and default branch |
| `pipelines.flights` | `read_repository` | operational | clear | - | - | the hosted repository whose own address the definition was read from |
| `pipelines.flights` | `file_id` | operational | clear | - | - | the text of the definition file the Station read for the Flight, none before that and in the rows of an earlier build |
| `pipelines.flights` | `file_read_at` | operational | clear | - | - | when the Station had read it. A Flight that repeats another has the time of that one |
| `pipelines.grant_counts` | `org_id` | operational | clear | - | - | - |
| `pipelines.grant_counts` | `id` | operational | clear | - | - | - |
| `pipelines.grant_counts` | `held` | operational | clear | - | - | the grants held |
| `pipelines.org_counts` | `org_id` | operational | clear | - | - | - |
| `pipelines.org_counts` | `id` | operational | clear | - | - | - |
| `pipelines.org_counts` | `held` | operational | clear | - | - | the pipelines held, the trash included until each is removed for good |
| `pipelines.outputs` | `org_id` | operational | clear | - | - | - |
| `pipelines.outputs` | `id` | operational | clear | - | - | - |
| `pipelines.outputs` | `flight_id` | operational | clear | - | - | - |
| `pipelines.outputs` | `attempt_id` | operational | clear | - | - | the attempt that wrote the output, or that shows it for a step taken over from an earlier Flight |
| `pipelines.outputs` | `step` | operational | clear | - | - | the name of the step, as the attempt names it |
| `pipelines.outputs` | `name` | operational | clear | - | - | the name the definition gave the output |
| `pipelines.outputs` | `type` | operational | clear | - | - | file or directory |
| `pipelines.outputs` | `path` | operational | clear | - | - | where it is in the workspace, of the step that wrote it and of each that needs it |
| `pipelines.outputs` | `object_id` | operational | clear | - | - | the stored object that holds the files |
| `pipelines.outputs` | `files` | operational | clear | - | - | how many files and links the output holds, as the Station counted them |
| `pipelines.outputs` | `bytes` | operational | clear | - | - | how many bytes the stored object holds, as the blob part counted them |
| `pipelines.outputs` | `sha256` | operational | clear | - | - | the SHA-256 of the stored object, which the Station that fetches it checks |
| `pipelines.outputs` | `created_at` | operational | clear | - | - | - |
| `pipelines.pipelines` | `org_id` | operational | clear | - | - | - |
| `pipelines.pipelines` | `id` | operational | clear | - | - | - |
| `pipelines.pipelines` | `name` | operational | clear | - | - | a slug of the Organization: letters, digits, dot, dash and underscore |
| `pipelines.pipelines` | `name_key` | operational | clear | - | - | the name in lower case, as bytes |
| `pipelines.pipelines` | `repository_url` | operational | clear | - | - | the address of the repository as given, https or ssh, never rewritten, it holds no credential |
| `pipelines.pipelines` | `credential_store` | operational | clear | - | - | the store a credential reference names, a reference, never a value |
| `pipelines.pipelines` | `credential_key` | operational | clear | - | - | the key in the store, a reference, never a value |
| `pipelines.pipelines` | `credential_field` | operational | clear | - | - | the field of the key, when the store holds several, a reference, never a value |
| `pipelines.pipelines` | `default_branch` | operational | clear | - | - | a branch name without refs/heads/ |
| `pipelines.pipelines` | `definition_path` | operational | clear | - | - | the path of the definition file in the repository, relative to its root |
| `pipelines.pipelines` | `settings` | operational | clear | - | - | a JSON object of the pipelines settings |
| `pipelines.pipelines` | `is_archived` | operational | clear | - | - | - |
| `pipelines.pipelines` | `state` | operational | clear | - | - | - |
| `pipelines.pipelines` | `version` | operational | clear | - | - | - |
| `pipelines.pipelines` | `trashed_at` | operational | clear | - | - | - |
| `pipelines.pipelines` | `created_at` | operational | clear | - | - | - |
| `pipelines.pipelines` | `updated_at` | operational | clear | - | - | - |
| `pipelines.pipelines` | `pool_id` | operational | clear | - | - | the pool of Stations that run the Flights of the pipeline, empty until one is named |
| `pipelines.pipelines` | `repository_id` | operational | clear | - | - | the id of the hosted repository whose pushes start the pipeline, none for a pipeline that only people start |
| `pipelines.pipelines` | `secret_refs` | operational | clear | - | - | patterns on full ref names that a secret of the pipeline may be used on besides the default branch, none for the default branch only |
| `pipelines.pipelines` | `purging_at` | operational | clear | - | - | when the removal for good of the pipeline began, empty until then |
| `pipelines.pipelines` | `secret_refs_since` | operational | clear | - | - | for each pattern of secret_refs that was named after the pipeline was made, when it was |
| `pipelines.pipelines` | `source_set_at` | operational | clear | - | - | when the address, the linked repository or the file of the pipeline last changed, empty when none has |
| `pipelines.pipelines` | `linked_push_order` | operational | clear | - | - | the number of the last push of the Organization when the pipeline was linked to its hosted repository: only a push with a larger one starts it |
| `pipelines.push_skips` | `org_id` | operational | clear | - | - | - |
| `pipelines.push_skips` | `id` | operational | clear | - | - | - |
| `pipelines.push_skips` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.push_skips` | `event_id` | operational | clear | - | - | the id of the signal of the push |
| `pipelines.push_skips` | `created_at` | operational | clear | - | - | - |
| `pipelines.secret_grants` | `org_id` | operational | clear | - | - | - |
| `pipelines.secret_grants` | `id` | operational | clear | - | - | - |
| `pipelines.secret_grants` | `store` | operational | clear | - | - | the name of the store a secret is kept in, never a value |
| `pipelines.secret_grants` | `key_pattern` | operational | clear | - | - | the key of the secret in its store, or a prefix that ends in a slash and a star, never a value |
| `pipelines.secret_grants` | `field` | operational | clear | - | - | the one field of the secret that is granted, empty for any |
| `pipelines.secret_grants` | `use` | operational | clear | - | - | secret for a secret a step names, git for the credential that clones the repository |
| `pipelines.secret_grants` | `target_kind` | operational | clear | - | - | repository or pipeline |
| `pipelines.secret_grants` | `target_id` | operational | clear | - | - | the id of the repository or the pipeline the secret is granted to |
| `pipelines.secret_grants` | `allow_any_pipeline` | operational | clear | - | - | for a grant to a repository, whether it covers every pipeline linked to it, now and later, which is a choice made out loud |
| `pipelines.secret_grants` | `definition_paths` | operational | clear | - | - | for a grant to a repository that is not for any pipeline, the definition paths of the pipelines it covers |
| `pipelines.secret_grants` | `granted_by_kind` | operational | clear | - | - | the kind of the principal that granted it |
| `pipelines.secret_grants` | `granted_by` | operational | clear | - | - | the id of the principal that granted it |
| `pipelines.secret_grants` | `created_at` | operational | clear | - | - | - |
| `pipelines.split_times` | `org_id` | operational | clear | - | - | - |
| `pipelines.split_times` | `id` | operational | clear | - | - | - |
| `pipelines.split_times` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.split_times` | `step` | operational | clear | - | - | the name of the step in the file |
| `pipelines.split_times` | `item_key` | operational | clear | - | - | the same for the same item in every run: a digest of its line in the list |
| `pipelines.split_times` | `mean_ms` | operational | clear | - | - | the mean of the runs, where a new run counts for a quarter |
| `pipelines.split_times` | `runs` | operational | clear | - | - | how many runs timed it |
| `pipelines.split_times` | `seen_at` | operational | clear | - | - | when a run timed it last |
| `pipelines.step_attempts` | `org_id` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `id` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `flight_id` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `step` | operational | clear | - | - | the name of the step in the definition |
| `pipelines.step_attempts` | `attempt` | operational | clear | - | - | which try of the step this is, from one |
| `pipelines.step_attempts` | `status` | operational | clear | - | - | pending, queued, claimed, running, succeeded, failed, skipped or canceled |
| `pipelines.step_attempts` | `needs` | operational | clear | - | - | the names of the steps this one waits for, a JSON array |
| `pipelines.step_attempts` | `item_id` | operational | clear | - | - | the queue item a Station holds for the attempt |
| `pipelines.step_attempts` | `image_reference` | operational | clear | - | - | the image the step ran in, named by the digest the Station pulled it at |
| `pipelines.step_attempts` | `exit_code` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `cause` | operational | clear | - | - | a code that says why the attempt failed |
| `pipelines.step_attempts` | `skip_kind` | operational | clear | - | - | why a step was skipped: condition or upstream |
| `pipelines.step_attempts` | `log_object_id` | operational | clear | - | - | the stored object that holds the log of the attempt |
| `pipelines.step_attempts` | `station_id` | operational | clear | - | - | the Station that ran the attempt |
| `pipelines.step_attempts` | `created_at` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `started_at` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `finished_at` | operational | clear | - | - | - |
| `pipelines.step_attempts` | `log_bytes` | operational | clear | - | - | how many bytes the log of the attempt holds, set when its result is accepted |
| `pipelines.step_attempts` | `artifact_count` | operational | clear | - | - | how many named artifacts the attempt kept |
| `pipelines.step_attempts` | `taken_from` | operational | clear | - | - | the id of the Flight the step ran in, none for a step of this Flight itself |
| `pipelines.step_attempts` | `taken_from_number` | operational | clear | - | - | the number of the Flight the step ran in |
| `pipelines.step_attempts` | `image_pin` | operational | clear | - | - | the digest of the image the step ran in before, which this attempt runs in too |
| `pipelines.step_attempts` | `due_at` | operational | clear | - | - | when an attempt that follows a failed one is queued, for a step that waits between its attempts |
| `pipelines.step_attempts` | `failure_allowed_at` | operational | clear | - | - | when the attempt failed for good with leave of the definition, so that the Flight goes on without it |
| `pipelines.step_attempts` | `after_failure` | operational | clear | - | - | what followed a failed attempt: again (another attempt), used_up (it was the last the definition allows), not_asked (the definition does not repeat this cause) or deadline (another could not begin before the deadline of the Flight) |
| `pipelines.step_attempts` | `may_run_until_at` | operational | clear | - | - | until when a Station that could not be asked may still run the attempt, for one that ended without its word, before which the same step is not run again |
| `pipelines.step_attempts` | `pool_id` | operational | clear | - | - | the pool of Stations the attempt was queued for |
| `pipelines.step_attempts` | `log_cut_at` | operational | clear | - | - | when the server ended the log because its Station was lost, so that its end may be missing, and none for a log its Station ended |
| `pipelines.step_attempts` | `log_cut_cause` | operational | clear | - | - | why the server took no more of a log its Station still sent: quota, size, parts, checksum or other, and none for a log that is whole or whose Station was lost |
| `pipelines.step_splits` | `org_id` | operational | clear | - | - | - |
| `pipelines.step_splits` | `id` | operational | clear | - | - | - |
| `pipelines.step_splits` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.step_splits` | `flight_id` | operational | clear | - | - | - |
| `pipelines.step_splits` | `step` | operational | clear | - | - | the name of the step in the file, without the number of a part |
| `pipelines.step_splits` | `parts` | operational | clear | - | - | how many parts there are |
| `pipelines.step_splits` | `items` | operational | clear | - | - | how many items the list named |
| `pipelines.step_splits` | `bytes` | operational | clear | - | - | how long the list was, one line for each item: all divisions of a Flight together are bounded by it |
| `pipelines.step_splits` | `items_key` | operational | clear | - | - | the same for the same items: a digest of their names in order, which the list of every part must give |
| `pipelines.step_splits` | `dealt_by` | operational | clear | - | - | time when earlier runs said how long an item takes, else name |
| `pipelines.step_splits` | `dealt` | operational | clear | - | - | for each part its items and how long they should take |
| `pipelines.step_splits` | `part_items` | operational | clear | - | - | how many items each part has, written with dealt so that a list of divisions does not read the items |
| `pipelines.step_splits` | `part_ms` | operational | clear | - | - | how long each part should take in milliseconds, written with dealt for the same reason |
| `pipelines.step_splits` | `created_at` | operational | clear | - | - | - |
| `pipelines.test_failures` | `org_id` | operational | clear | - | - | - |
| `pipelines.test_failures` | `id` | operational | clear | - | - | - |
| `pipelines.test_failures` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.test_failures` | `flight_id` | operational | clear | - | - | - |
| `pipelines.test_failures` | `attempt_id` | operational | clear | - | - | the attempt the test ran in |
| `pipelines.test_failures` | `step` | operational | clear | - | - | the name of the step, as the attempt names it |
| `pipelines.test_failures` | `revision` | operational | clear | - | - | the commit the test ran at |
| `pipelines.test_failures` | `test_key` | operational | clear | - | - | the same for the same test in every run: a digest of its suite, name, file and variant |
| `pipelines.test_failures` | `suite` | operational | clear | - | - | the suite, class or package of the test, as its report names it |
| `pipelines.test_failures` | `name` | operational | clear | - | - | the name of the test, as its report names it |
| `pipelines.test_failures` | `file` | operational | clear | - | - | the file of the test, empty when its report names none |
| `pipelines.test_failures` | `variant` | operational | clear | - | - | what the test ran as when it runs several ways, such as a browser |
| `pipelines.test_failures` | `status` | operational | clear | - | - | failed, errored, or passed for one that passed only when it was tried again |
| `pipelines.test_failures` | `duration_ms` | operational | clear | - | - | - |
| `pipelines.test_failures` | `message_sealed` | secret | sealed | showing why the test failed | `row-lifetime` | the output of the code under test, so it is held as the strictest class a module may seal into, sealed under the Organization key with the row id as the row |
| `pipelines.test_failures` | `is_flaky` | operational | clear | - | - | the test also passed at the same commit |
| `pipelines.test_failures` | `created_at` | operational | clear | - | - | - |
| `pipelines.test_reports` | `org_id` | operational | clear | - | - | - |
| `pipelines.test_reports` | `id` | operational | clear | - | - | - |
| `pipelines.test_reports` | `pipeline_id` | operational | clear | - | - | - |
| `pipelines.test_reports` | `flight_id` | operational | clear | - | - | - |
| `pipelines.test_reports` | `attempt_id` | operational | clear | - | - | the attempt that shows the report |
| `pipelines.test_reports` | `ran_attempt_id` | operational | clear | - | - | the attempt the tests ran in: another one when the step was taken over by a repeat |
| `pipelines.test_reports` | `step` | operational | clear | - | - | the name of the step, as the attempt names it |
| `pipelines.test_reports` | `attempt` | operational | clear | - | - | the number of the attempt |
| `pipelines.test_reports` | `revision` | operational | clear | - | - | the commit the tests ran at |
| `pipelines.test_reports` | `object_id` | operational | clear | - | - | the stored object that holds the list of all tests, none when it was not kept |
| `pipelines.test_reports` | `bytes` | operational | clear | - | - | how many bytes the stored list holds |
| `pipelines.test_reports` | `files` | operational | clear | - | - | how many result files were read |
| `pipelines.test_reports` | `total` | operational | clear | - | - | - |
| `pipelines.test_reports` | `passed` | operational | clear | - | - | - |
| `pipelines.test_reports` | `failed` | operational | clear | - | - | tests with an assertion that did not hold |
| `pipelines.test_reports` | `errored` | operational | clear | - | - | tests that could not run to their end |
| `pipelines.test_reports` | `skipped` | operational | clear | - | - | - |
| `pipelines.test_reports` | `flaky` | operational | clear | - | - | tests that passed only when their tool tried them again, counted among the passed |
| `pipelines.test_reports` | `listed` | operational | clear | - | - | how many tests the stored list holds |
| `pipelines.test_reports` | `duration_ms` | operational | clear | - | - | - |
| `pipelines.test_reports` | `is_complete` | operational | clear | - | - | every file was read whole and every test that did not succeed has a row, so that a test without one succeeded or was skipped |
| `pipelines.test_reports` | `problems` | operational | clear | - | - | the files that could not be read, or not whole, and why |
| `pipelines.test_reports` | `created_at` | operational | clear | - | - | - |
| `pipelines.test_reports` | `items_key` | operational | clear | - | - | the same for the same items: a digest of those of the part the tests ran in, none for a step that is not divided |
| `registry.contents` | `org_id` | operational | clear | - | - | - |
| `registry.contents` | `id` | operational | clear | - | - | what holds the object in blob storage |
| `registry.contents` | `repository_id` | operational | clear | - | - | the repository the bytes were first sent to, a note with no key, as other repositories may hold them after a mount |
| `registry.contents` | `kind` | operational | clear | - | - | - |
| `registry.contents` | `object_id` | operational | clear | - | - | - |
| `registry.contents` | `lease_token` | operational | clear | - | - | the number of the writer of the upload, a fencing counter |
| `registry.contents` | `size` | operational | clear | - | - | empty while the upload is under way |
| `registry.contents` | `started_by_kind` | operational | clear | - | - | - |
| `registry.contents` | `started_by` | operational | clear | - | - | - |
| `registry.contents` | `created_at` | operational | clear | - | - | - |
| `registry.contents` | `touched_at` | operational | clear | - | - | - |
| `registry.links` | `org_id` | operational | clear | - | - | - |
| `registry.links` | `id` | operational | clear | - | - | - |
| `registry.links` | `repository_id` | operational | clear | - | - | - |
| `registry.links` | `content_id` | operational | clear | - | - | - |
| `registry.links` | `digest_sealed` | customer-content | sealed | - | - | the digest of the blob, which tells what the Organization stores |
| `registry.links` | `digest_bidx` | customer-content | blind of `digest_sealed` | - | - | - |
| `registry.links` | `touched_at` | operational | clear | - | - | - |
| `registry.links` | `collected_at` | operational | clear | - | - | when the collection stopped showing it, removed after the grace unless a manifest takes it back |
| `registry.manifest_needs` | `org_id` | operational | clear | - | - | - |
| `registry.manifest_needs` | `id` | operational | clear | - | - | - |
| `registry.manifest_needs` | `manifest_id` | operational | clear | - | - | - |
| `registry.manifest_needs` | `link_id` | operational | clear | - | - | - |
| `registry.manifest_needs` | `child_id` | operational | clear | - | - | - |
| `registry.manifests` | `org_id` | operational | clear | - | - | - |
| `registry.manifests` | `id` | operational | clear | - | - | - |
| `registry.manifests` | `repository_id` | operational | clear | - | - | - |
| `registry.manifests` | `content_id` | operational | clear | - | - | - |
| `registry.manifests` | `digest_sealed` | customer-content | sealed | - | - | the digest of the manifest |
| `registry.manifests` | `digest_bidx` | customer-content | blind of `digest_sealed` | - | - | - |
| `registry.manifests` | `media_type` | operational | clear | - | - | one of the media types of a manifest the registry takes |
| `registry.manifests` | `size` | operational | clear | - | - | - |
| `registry.manifests` | `total_size` | operational | clear | - | - | the sizes of what it names, added up |
| `registry.manifests` | `pushed_by_kind` | operational | clear | - | - | - |
| `registry.manifests` | `pushed_by` | operational | clear | - | - | - |
| `registry.manifests` | `pushed_at` | operational | clear | - | - | - |
| `registry.repositories` | `org_id` | operational | clear | - | - | - |
| `registry.repositories` | `id` | operational | clear | - | - | - |
| `registry.repositories` | `name` | operational | clear | - | - | an address: the path after the Organization, as a client writes it |
| `registry.repositories` | `created_by_kind` | operational | clear | - | - | - |
| `registry.repositories` | `created_by` | operational | clear | - | - | - |
| `registry.repositories` | `created_at` | operational | clear | - | - | - |
| `registry.repositories` | `deleted_at` | operational | clear | - | - | when it was deleted, from which time nothing shows it |
| `registry.tags` | `org_id` | operational | clear | - | - | - |
| `registry.tags` | `id` | operational | clear | - | - | - |
| `registry.tags` | `repository_id` | operational | clear | - | - | - |
| `registry.tags` | `name` | operational | clear | - | - | a name a person gives, as a ref name is |
| `registry.tags` | `name_key` | operational | clear | - | - | the name as bytes |
| `registry.tags` | `manifest_id` | operational | clear | - | - | - |
| `registry.tags` | `moved_by_kind` | operational | clear | - | - | - |
| `registry.tags` | `moved_by` | operational | clear | - | - | - |
| `registry.tags` | `moved_at` | operational | clear | - | - | - |
| `toggles.quota_locks` | `org_id` | operational | clear | - | - | - |
| `toggles.quota_locks` | `id` | operational | clear | - | - | - |
| `toggles.quota_locks` | `kind` | operational | clear | - | - | - |
| `toggles.removed_keys` | `org_id` | operational | clear | - | - | - |
| `toggles.removed_keys` | `id` | operational | clear | - | - | - |
| `toggles.removed_keys` | `project_id` | operational | clear | - | - | the Project the removed toggle belonged to |
| `toggles.removed_keys` | `key` | operational | clear | - | - | the key the removed toggle had |
| `toggles.states` | `org_id` | operational | clear | - | - | - |
| `toggles.states` | `id` | operational | clear | - | - | - |
| `toggles.states` | `toggle_id` | operational | clear | - | - | - |
| `toggles.states` | `environment_id` | operational | clear | - | - | the id of the environment, which the delivery module owns: the state belongs to this environment and to no other that may take its name |
| `toggles.states` | `environment` | operational | clear | - | - | the name the environment had when the state was last changed, kept to be shown in the ledger and the answers |
| `toggles.states` | `is_enabled` | operational | clear | - | - | whether the state is on, a copy of what the body says |
| `toggles.states` | `prerequisite_keys` | operational | clear | - | - | the keys of the toggles the state names as prerequisites, a copy of what the body says, at most ten |
| `toggles.states` | `body` | operational | clear | - | - | the state the evaluator reads, checked against its bounds before it is kept, and the values of its clauses may name a person (an email, a user id), so it is customer content kept in the clear until a module can hold a sealed column |
| `toggles.states` | `version` | operational | clear | - | - | counts the changes of the state, for the ETag |
| `toggles.states` | `changed_by_kind` | operational | clear | - | - | the kind of the principal that last changed the state |
| `toggles.states` | `changed_by` | operational | clear | - | - | the id of the principal that last changed the state |
| `toggles.states` | `updated_at` | operational | clear | - | - | - |
| `toggles.toggles` | `org_id` | operational | clear | - | - | - |
| `toggles.toggles` | `id` | operational | clear | - | - | - |
| `toggles.toggles` | `project_id` | operational | clear | - | - | the Project of the Organization the toggle belongs to, which the kernel keeps, and in which the key is unique |
| `toggles.toggles` | `key` | operational | clear | - | - | the key an application asks for, unique in the Project |
| `toggles.toggles` | `description` | operational | clear | - | - | what the toggle is for, in words a person wrote |
| `toggles.toggles` | `value_type` | operational | clear | - | - | boolean, string, number or json |
| `toggles.toggles` | `kind` | operational | clear | - | - | release, kill, experiment, operational or permission |
| `toggles.toggles` | `salt` | operational | clear | - | - | the text that fixes the buckets of a percentage rollout, never changed once made |
| `toggles.toggles` | `safe_value` | operational | clear | - | - | the value of a kill switch that stops the risky thing, empty for another kind |
| `toggles.toggles` | `is_archived` | operational | clear | - | - | an archived toggle is not served and takes no change of state |
| `toggles.toggles` | `version` | operational | clear | - | - | counts the changes of the definition, for the ETag |
| `toggles.toggles` | `created_by_kind` | operational | clear | - | - | the kind of the principal that made the toggle |
| `toggles.toggles` | `created_by` | operational | clear | - | - | the id of the principal that made the toggle |
| `toggles.toggles` | `created_at` | operational | clear | - | - | - |
| `toggles.toggles` | `updated_at` | operational | clear | - | - | - |
| `vault.entries` | `org_id` | operational | clear | - | - | - |
| `vault.entries` | `id` | operational | clear | - | - | - |
| `vault.entries` | `name` | operational | clear | - | - | the name a pipeline writes to use the entry, unique in the Organization |
| `vault.entries` | `use` | operational | clear | - | - | env for a variable of a step, git for a Git credential, registry for a registry credential |
| `vault.entries` | `store_kind` | operational | clear | - | - | the kind of store the value is kept in: vault or kubernetes, read on a Station |
| `vault.entries` | `store_name` | operational | clear | - | - | the name of the store in the store file of the Stations |
| `vault.entries` | `key` | operational | clear | - | - | the key of the secret in its store, never the value |
| `vault.entries` | `field` | operational | clear | - | - | the field of the key, empty when the store holds one value under it |
| `vault.entries` | `description` | operational | clear | - | - | what the entry is for, in words a person wrote, never a value |
| `vault.entries` | `created_by_kind` | operational | clear | - | - | the kind of the principal that made the entry |
| `vault.entries` | `created_by` | operational | clear | - | - | the id of the principal that made the entry |
| `vault.entries` | `created_at` | operational | clear | - | - | - |
| `vault.entries` | `updated_at` | operational | clear | - | - | - |

## Stores of objects

No kind of store has registered in `quality/stores.json` yet.
