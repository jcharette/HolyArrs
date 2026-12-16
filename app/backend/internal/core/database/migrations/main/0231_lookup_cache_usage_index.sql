-- Covering expression index for LookupCache.Usage and LookupCache.CapTo so
-- size reporting reads compact (kind, bytes) entries instead of scanning the
-- full lookup_cache table and its body blobs.
CREATE INDEX lookup_cache_kind_bytes ON lookup_cache (
    CASE WHEN instr(key, '|') > 0 THEN substr(key, 1, instr(key, '|') - 1) ELSE 'other' END,
    length(body) + length(key)
);
