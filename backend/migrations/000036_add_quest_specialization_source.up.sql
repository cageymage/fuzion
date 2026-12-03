-- 'quest' values come from the completed specialization quest, which shows the character
-- picked it once, not that it still has it, so they give way to a 'manual' value. A
-- 'manual' row with no specialization records someone choosing none, which the sync must
-- not fill back in.
ALTER TABLE professions
    DROP CONSTRAINT professions_specialization_source_check,
    DROP CONSTRAINT professions_specialization_has_source,
    ADD CONSTRAINT professions_specialization_source_check
        CHECK (specialization_source IN ('blizzard', 'quest', 'manual')),
    ADD CONSTRAINT professions_specialization_has_source
        CHECK (specialization_source IS NOT NULL OR specialization IS NULL),
    ADD CONSTRAINT professions_only_manual_chooses_none
        CHECK (specialization IS NOT NULL OR specialization_source IS NULL OR specialization_source = 'manual');
