-- name: EraseTags :execrows
DELETE FROM registry.tags d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.tags x WHERE x.org_id = @org_id LIMIT @batch::int);

-- name: EraseNeeds :execrows
DELETE FROM registry.manifest_needs d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.manifest_needs x WHERE x.org_id = @org_id LIMIT @batch::int);

-- name: EraseManifests :execrows
DELETE FROM registry.manifests d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.manifests x WHERE x.org_id = @org_id LIMIT @batch::int);

-- name: EraseLinks :execrows
DELETE FROM registry.links d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.links x WHERE x.org_id = @org_id LIMIT @batch::int);

-- name: EraseContents :execrows
DELETE FROM registry.contents d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.contents x WHERE x.org_id = @org_id LIMIT @batch::int);

-- name: ErasePullCounts :execrows
DELETE FROM registry.pull_counts d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.pull_counts x WHERE x.org_id = @org_id LIMIT @batch::int);

-- name: EraseRepositories :execrows
DELETE FROM registry.repositories d WHERE d.org_id = @org_id AND d.id IN (SELECT x.id FROM registry.repositories x WHERE x.org_id = @org_id LIMIT @batch::int);
