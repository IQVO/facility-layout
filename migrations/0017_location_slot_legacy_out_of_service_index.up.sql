-- ADR-0053: the boot backfill lists, ordered by code, the slots stored
-- UnderMaintenance with no out-of-service period. This partial index holds
-- only those rows (none once the backfill is done), so the query that runs
-- at every start reads an index instead of scanning location_slots. The
-- predicate matches the query literally (status = 'UnderMaintenance' AND
-- out_of_service_reason IS NULL); a change to one needs the other.
CREATE INDEX IF NOT EXISTS idx_location_slots_legacy_out_of_service
    ON location_slots (code)
    WHERE status = 'UnderMaintenance' AND out_of_service_reason IS NULL;
