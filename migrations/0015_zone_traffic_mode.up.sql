-- ADR-0049: who may work in a zone — PEDESTRIAN (people; the default and
-- what every zone registered before this migration means), ROBOT_ONLY or
-- SHARED. NOT NULL DEFAULT 'PEDESTRIAN', not nullable like a slot's
-- handling_unit: absence has exactly one meaning here, so there is no
-- "none recorded" state to preserve. The default backfills every existing
-- row; the CHECK is the stored vocabulary of shared.ParseTrafficMode.
ALTER TABLE zones
    ADD COLUMN traffic_mode TEXT NOT NULL DEFAULT 'PEDESTRIAN',
    ADD CONSTRAINT zones_traffic_mode_check
        CHECK (traffic_mode IN ('PEDESTRIAN', 'ROBOT_ONLY', 'SHARED'));
