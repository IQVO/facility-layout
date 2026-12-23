-- ADR-0054: how the locations of an aisle are reached. access_class is the
-- aisle's default class and level_access a JSON object of per-level
-- overrides keyed by the exact sixth segment of a location code
-- ({"01": "FLOOR", "06": "LIFT_HIGH"}).
--
-- Both columns are nullable with no default, the shape of the other optional
-- aisle facts (the centreline columns, 0003): NULL is the one stored form of
-- "no requirement recorded", which is what every aisle registered before this
-- migration means and what clearing a profile writes back. The repository
-- never stores an empty object. The CHECKs are the stored vocabulary of
-- shared.ParseAccessClass and the object shape; the level keys and class
-- values inside the JSON are validated by the domain on write and by the
-- repository on read.
--
-- There is no version column: a declaration is a full replacement written by
-- its own statement (SaveAccessProfile), which touches only these two
-- columns, so no other aisle write can revert it and the last of two
-- declarations wins.
ALTER TABLE aisles
    ADD COLUMN access_class TEXT,
    ADD COLUMN level_access JSONB,
    ADD CONSTRAINT aisles_access_class_check
        CHECK (access_class IS NULL OR access_class IN ('FLOOR', 'STEP', 'LIFT_LOW', 'LIFT_HIGH', 'VNA')),
    ADD CONSTRAINT aisles_level_access_check
        CHECK (level_access IS NULL OR jsonb_typeof(level_access) = 'object');
