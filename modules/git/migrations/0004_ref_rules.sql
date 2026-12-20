-- The rules of the refs of a repository, and the rules of the Organization that every repository inherits. A rule covers the refs a pattern
-- of full ref names names (refs/heads/main, refs/heads/release/*, refs/tags/v*) and says what may be done to them: deleted, forced, pushed
-- to directly, created (and by whom, when not by everyone), and who may bypass it, with the reason. A rule of the Organization has no
-- repository. A ref is held to the strictest of every rule that covers it, so a rule of a repository only ever adds to the Organization's.
-- The default branch of every repository has a rule made with it (is_default): no deletion and no forced update, which an administrator can
-- change or remove. A repository, and the Organization, has a bounded number of rules (the module's MaxRefRules).
CREATE TABLE git.ref_rules (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid,
    pattern text NOT NULL,
    allow_delete boolean NOT NULL DEFAULT true,
    allow_force boolean NOT NULL DEFAULT true,
    allow_direct boolean NOT NULL DEFAULT true,
    allow_create boolean NOT NULL DEFAULT true,
    creator_ids uuid[] NOT NULL DEFAULT '{}',
    bypass_ids uuid[] NOT NULL DEFAULT '{}',
    bypass_reason text NOT NULL DEFAULT '',
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    made_by uuid NOT NULL,
    CONSTRAINT ref_rules_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT ref_rules_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT ref_rules_pattern_check CHECK (length(pattern) BETWEEN 6 AND 200 AND pattern LIKE 'refs/%'),
    CONSTRAINT ref_rules_bypass_reason_check CHECK (length(bypass_reason) <= 200),
    CONSTRAINT ref_rules_bypass_check CHECK (bypass_ids = '{}' OR bypass_reason <> ''),
    CONSTRAINT ref_rules_people_check CHECK (array_length(creator_ids, 1) IS NULL OR array_length(creator_ids, 1) <= 50),
    CONSTRAINT ref_rules_bypassers_check CHECK (array_length(bypass_ids, 1) IS NULL OR array_length(bypass_ids, 1) <= 50)
);

-- One rule for a pattern in a repository, and one in the Organization; the lists read these indexes in the order of the patterns.
CREATE UNIQUE INDEX ref_rules_org_id_repository_id_pattern_key ON git.ref_rules (org_id, repository_id, pattern) WHERE repository_id IS NOT NULL;
CREATE UNIQUE INDEX ref_rules_org_id_pattern_key ON git.ref_rules (org_id, pattern) WHERE repository_id IS NULL;

-- Every repository that is live now gets the rule of its default branch, in this migration: before the table is under the wall, which
-- refuses a statement that is not the module's own. A default branch that is not a plain name (it holds a character a pattern gives a
-- meaning to) is left out, and the storage's own floor, which refuses the deletion and the forced update of the default branch whatever
-- the rules say, still holds for it.
INSERT INTO git.ref_rules (org_id, id, repository_id, pattern, allow_delete, allow_force, is_default, made_by)
SELECT r.org_id, gen_random_uuid(), r.id, 'refs/heads/' || r.default_branch, false, false, true, '00000000-0000-0000-0000-000000000000'
FROM git.repositories r
WHERE r.state = 'live' AND r.default_branch !~ '[*?\[\]~^:{}\\ ]';

SELECT kernel.wall('git.ref_rules');

COMMENT ON TABLE git.ref_rules IS 'class=operational; about=the rules of the refs of a repository and of the Organization, by pattern of full ref names';
COMMENT ON COLUMN git.ref_rules.org_id IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.id IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.repository_id IS 'class=operational; note=the repository the rule is of, none for a rule of the Organization';
COMMENT ON COLUMN git.ref_rules.pattern IS 'class=operational; note=the full ref names the rule covers';
COMMENT ON COLUMN git.ref_rules.allow_delete IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.allow_force IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.allow_direct IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.allow_create IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.creator_ids IS 'class=operational; note=who may make a ref the rule covers although creation is not allowed, by id';
COMMENT ON COLUMN git.ref_rules.bypass_ids IS 'class=operational; note=who may do what the rule forbids, by id, and every use is recorded with the reason';
COMMENT ON COLUMN git.ref_rules.bypass_reason IS 'class=operational; note=why those may bypass the rule, shown with every use';
COMMENT ON COLUMN git.ref_rules.is_default IS 'class=operational; note=made with the repository for its default branch, not by a person';
COMMENT ON COLUMN git.ref_rules.created_at IS 'class=operational';
COMMENT ON COLUMN git.ref_rules.made_by IS 'class=operational; note=who made the rule, by id of the person, service account or token that acted, all zeros for a rule the migration made';
