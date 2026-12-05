UPDATE professions SET specialization = NULL, specialization_source = NULL
WHERE specialization_source = 'quest' OR specialization IS NULL;

ALTER TABLE professions
    DROP CONSTRAINT professions_only_manual_chooses_none,
    DROP CONSTRAINT professions_specialization_has_source,
    DROP CONSTRAINT professions_specialization_source_check,
    ADD CONSTRAINT professions_specialization_source_check
        CHECK (specialization_source IN ('blizzard', 'manual')),
    ADD CONSTRAINT professions_specialization_has_source
        CHECK ((specialization IS NULL) = (specialization_source IS NULL));
