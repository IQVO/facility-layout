ALTER TABLE zones
    DROP CONSTRAINT IF EXISTS zones_traffic_mode_check,
    DROP COLUMN IF EXISTS traffic_mode;
