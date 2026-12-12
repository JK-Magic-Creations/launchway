-- What every table and column that the earlier migrations made holds (docs/classification.md). The declarations are comments, so they
-- travel with the schema and can be read in the database (\d+) and by the migration check, which holds the whole set to the rules.
--
-- Everything in these tables is operational: ids, states, counters, times, names of servers. Two columns hold text that a
-- person or a module writes, and say so: kernel.jobs.payload (parameters, by the rule that a payload carries references and
-- never the data itself) and the display name of an Organization.

COMMENT ON TABLE kernel.audit_outbox IS 'class=operational; about=the audit events of the kernel global work, waiting to be read and cleared';
COMMENT ON COLUMN kernel.audit_outbox.id IS 'class=operational';
COMMENT ON COLUMN kernel.audit_outbox.recorded_at IS 'class=operational';
COMMENT ON COLUMN kernel.audit_outbox.cell IS 'class=operational';
COMMENT ON COLUMN kernel.audit_outbox.reason IS 'class=operational; note=a reason from the kernel own list of reasons';
COMMENT ON COLUMN kernel.audit_outbox.subject_id IS 'class=operational; note=the id of what the event is about, a random identifier and no attribute of anyone';

COMMENT ON TABLE kernel.job_count_changes IS 'class=operational; about=what each statement that changed jobs added to or took from the counts';
COMMENT ON COLUMN kernel.job_count_changes.id IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.scheduled IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.pending IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.running IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.failed IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.parked IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.joined_oldest_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.left_oldest_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_count_changes.changed_at IS 'class=operational';

COMMENT ON TABLE kernel.job_counts IS 'class=operational; about=how many jobs each Organization has in each state, folded from the changes';
COMMENT ON COLUMN kernel.job_counts.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.job_counts.scheduled IS 'class=operational';
COMMENT ON COLUMN kernel.job_counts.pending IS 'class=operational';
COMMENT ON COLUMN kernel.job_counts.running IS 'class=operational';
COMMENT ON COLUMN kernel.job_counts.failed IS 'class=operational';
COMMENT ON COLUMN kernel.job_counts.parked IS 'class=operational';
COMMENT ON COLUMN kernel.job_counts.oldest_ready_at IS 'class=operational';

COMMENT ON TABLE kernel.job_orgs IS 'class=operational; about=the Organizations that have work, and whose turn it is';
COMMENT ON COLUMN kernel.job_orgs.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.job_orgs.is_ready IS 'class=operational';
COMMENT ON COLUMN kernel.job_orgs.is_full IS 'class=operational';
COMMENT ON COLUMN kernel.job_orgs.due_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_orgs.weight IS 'class=operational';

COMMENT ON TABLE kernel.job_schedules IS 'class=operational; about=the schedules of the whole cell and when each last fired';
COMMENT ON COLUMN kernel.job_schedules.id IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.name IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.period_ms IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.next_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.fence IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.last_fired_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.fired_by IS 'class=operational; note=the name of a server';
COMMENT ON COLUMN kernel.job_schedules.running_until_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.last_finished_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.late_ms IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.missed_periods IS 'class=operational';
COMMENT ON COLUMN kernel.job_schedules.late_reason IS 'class=operational; note=why a run was late, in the kernel words';

COMMENT ON TABLE kernel.job_servers IS 'class=operational; about=the servers of the cell that are alive';
COMMENT ON COLUMN kernel.job_servers.id IS 'class=operational';
COMMENT ON COLUMN kernel.job_servers.name IS 'class=operational; note=the name of a server';
COMMENT ON COLUMN kernel.job_servers.seen_at IS 'class=operational';
COMMENT ON COLUMN kernel.job_servers.is_saturated IS 'class=operational';

COMMENT ON TABLE kernel.job_singletons IS 'class=operational; about=the work that exactly one server of the cell does, and who holds it';
COMMENT ON COLUMN kernel.job_singletons.id IS 'class=operational';
COMMENT ON COLUMN kernel.job_singletons.name IS 'class=operational';
COMMENT ON COLUMN kernel.job_singletons.holder IS 'class=operational; note=the name of a server';
COMMENT ON COLUMN kernel.job_singletons.fence IS 'class=operational';
COMMENT ON COLUMN kernel.job_singletons.lease_expires_at IS 'class=operational';

COMMENT ON TABLE kernel.job_wakes IS 'class=operational; about=a note that an Organization has work or that a job at its limit ended';
COMMENT ON COLUMN kernel.job_wakes.id IS 'class=operational';
COMMENT ON COLUMN kernel.job_wakes.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.job_wakes.is_ready IS 'class=operational';
COMMENT ON COLUMN kernel.job_wakes.is_full_clear IS 'class=operational';
COMMENT ON COLUMN kernel.job_wakes.due_at IS 'class=operational';

COMMENT ON TABLE kernel.jobs IS 'class=operational; about=the queue of background jobs of each Organization';
COMMENT ON COLUMN kernel.jobs.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.id IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.topic IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.payload_version IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.payload IS 'class=operational; note=the parameters of a job: identifiers and settings, JSON of at most 64 KiB, a job never carries a secret, personal data or customer content in its payload but a reference to where that is kept';
COMMENT ON COLUMN kernel.jobs.state IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.priority IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.run_at IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.dedup_key IS 'class=operational; note=made from identifiers by the module that enqueues the job, never from personal data';
COMMENT ON COLUMN kernel.jobs.attempts IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.releases IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.max_attempts IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.timeout_ms IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.fence IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.lease_expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.leased_by IS 'class=operational; note=the name of the server that holds the lease';
COMMENT ON COLUMN kernel.jobs.last_error IS 'class=operational; note=the text of the error of the last failed run, cut to 2000 characters, and errors carry no values of protected data';
COMMENT ON COLUMN kernel.jobs.park_reason IS 'class=operational; note=why a job was parked, in the kernel words';
COMMENT ON COLUMN kernel.jobs.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.jobs.updated_at IS 'class=operational';

COMMENT ON TABLE kernel.organization_create_keys IS 'class=operational; about=idempotency keys of requests that create an Organization, kept for a day';
COMMENT ON COLUMN kernel.organization_create_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.organization_create_keys.principal IS 'class=operational; note=an opaque identifier that the identity part gives the caller, never a name or an address (the key is a reference to the caller, not data about them)';
COMMENT ON COLUMN kernel.organization_create_keys.idem_key IS 'class=operational; note=a random key the caller made up for the request';
COMMENT ON COLUMN kernel.organization_create_keys.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.organization_create_keys.slug IS 'class=operational; note=the Organization address, as in kernel.organizations';
COMMENT ON COLUMN kernel.organization_create_keys.name IS 'class=operational; note=the display name the customer chose, as in kernel.organizations';
COMMENT ON COLUMN kernel.organization_create_keys.expires_at IS 'class=operational';
COMMENT ON COLUMN kernel.organization_create_keys.created_at IS 'class=operational';

COMMENT ON TABLE kernel.organization_limits IS 'class=operational; about=a number for each named limit of an Organization';
COMMENT ON COLUMN kernel.organization_limits.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.organization_limits.id IS 'class=operational';
COMMENT ON COLUMN kernel.organization_limits.limit_key IS 'class=operational';
COMMENT ON COLUMN kernel.organization_limits.amount IS 'class=operational';
COMMENT ON COLUMN kernel.organization_limits.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.organization_limits.updated_at IS 'class=operational';

COMMENT ON TABLE kernel.organizations IS 'class=operational; about=the Organizations of the installation: the address, the display name, the state and the cell of each';
COMMENT ON COLUMN kernel.organizations.id IS 'class=operational';
COMMENT ON COLUMN kernel.organizations.slug IS 'class=operational; note=the Organization address, which appears in URLs';
COMMENT ON COLUMN kernel.organizations.name IS 'class=operational; note=the display name the customer chose, shown to its members: a business name, never a place for personal or secret data';
COMMENT ON COLUMN kernel.organizations.state IS 'class=operational';
COMMENT ON COLUMN kernel.organizations.previous_state IS 'class=operational';
COMMENT ON COLUMN kernel.organizations.home_cell IS 'class=operational';
COMMENT ON COLUMN kernel.organizations.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.organizations.updated_at IS 'class=operational';

COMMENT ON TABLE kernel.reserved_slugs IS 'class=operational; about=the words no Organization may take as its address';
COMMENT ON COLUMN kernel.reserved_slugs.id IS 'class=operational';
COMMENT ON COLUMN kernel.reserved_slugs.word IS 'class=operational';
COMMENT ON COLUMN kernel.reserved_slugs.reason IS 'class=operational; note=why a word is reserved, written by the operator';
COMMENT ON COLUMN kernel.reserved_slugs.added_at IS 'class=operational';

COMMENT ON TABLE kernel.schema_migrations IS 'class=operational; about=the ledger of the migrations that have been applied, with a checksum of each file';
COMMENT ON COLUMN kernel.schema_migrations.id IS 'class=operational';
COMMENT ON COLUMN kernel.schema_migrations.source IS 'class=operational';
COMMENT ON COLUMN kernel.schema_migrations.version IS 'class=operational';
COMMENT ON COLUMN kernel.schema_migrations.name IS 'class=operational';
COMMENT ON COLUMN kernel.schema_migrations.checksum IS 'class=operational; note=a SHA-256 of the text of a migration file, which is public code';
COMMENT ON COLUMN kernel.schema_migrations.is_transactional IS 'class=operational';
COMMENT ON COLUMN kernel.schema_migrations.applied_at IS 'class=operational';
COMMENT ON COLUMN kernel.schema_migrations.duration_ms IS 'class=operational';
