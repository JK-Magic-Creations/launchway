SELECT (SELECT count(*) FROM kernel.blob_quota_slices),
       (SELECT count(*) FROM kernel.blob_quota_totals),
       (SELECT count(*) FROM kernel.blob_placements),
       (SELECT count(*) FROM pg_class
        WHERE oid IN ('kernel.blob_quota_slices'::regclass, 'kernel.blob_quota_totals'::regclass, 'kernel.blob_placements'::regclass)
          AND relforcerowsecurity)
