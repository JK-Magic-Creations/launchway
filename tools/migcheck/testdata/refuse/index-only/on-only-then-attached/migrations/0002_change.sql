CREATE INDEX events_org_id_name_idx ON ONLY probe.events (org_id, name);

CREATE INDEX events_2026_org_id_name_idx ON probe.events_2026 (org_id, name);

ALTER INDEX probe.events_org_id_name_idx ATTACH PARTITION probe.events_2026_org_id_name_idx;
