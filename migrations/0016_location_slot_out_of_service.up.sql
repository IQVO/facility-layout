-- ADR-0052: a slot taken out of service is stored status 'UnderMaintenance'
-- (the status column already holds that value) plus the period: why, since
-- when, and the optional expected return. All three are NULL on every row
-- that is not out of service, and on a row stored UnderMaintenance before
-- this migration (it reads as reason OTHER with an unknown start). The CHECKs
-- keep the period whole and only on an UnderMaintenance row; the reason
-- vocabulary is shared.ParseOutOfServiceReason.
ALTER TABLE location_slots
    ADD COLUMN out_of_service_reason TEXT NULL,
    ADD COLUMN out_of_service_since TIMESTAMPTZ NULL,
    ADD COLUMN out_of_service_expected_back_at TIMESTAMPTZ NULL,
    ADD CONSTRAINT location_slots_out_of_service_reason_check
        CHECK (out_of_service_reason IN ('REPAIR', 'CLEANING', 'DAMAGE', 'INSPECTION', 'OTHER')),
    ADD CONSTRAINT location_slots_out_of_service_period_check
        CHECK ((out_of_service_reason IS NULL) = (out_of_service_since IS NULL)
            AND (out_of_service_expected_back_at IS NULL OR out_of_service_since IS NOT NULL)
            AND (out_of_service_reason IS NULL OR status = 'UnderMaintenance'));
