-- Reverts 0018_aisle_access_profile.up.sql.
ALTER TABLE aisles
    DROP CONSTRAINT IF EXISTS aisles_level_access_check,
    DROP CONSTRAINT IF EXISTS aisles_access_class_check,
    DROP COLUMN IF EXISTS level_access,
    DROP COLUMN IF EXISTS access_class;
