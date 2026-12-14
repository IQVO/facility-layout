ALTER TABLE location_slots
    DROP CONSTRAINT IF EXISTS location_slots_out_of_service_period_check,
    DROP CONSTRAINT IF EXISTS location_slots_out_of_service_reason_check,
    DROP COLUMN IF EXISTS out_of_service_expected_back_at,
    DROP COLUMN IF EXISTS out_of_service_since,
    DROP COLUMN IF EXISTS out_of_service_reason;
