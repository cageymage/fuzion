-- One row per raid attunement a character has started. Progress only rises and
-- attuned_at stays once set: a completed quest is never un-completed.
CREATE TABLE character_attunements (
    character_id    uuid        NOT NULL REFERENCES characters (id) ON DELETE CASCADE,
    attunement      text        NOT NULL,
    completed_steps smallint    NOT NULL CHECK (completed_steps > 0),
    total_steps     smallint    NOT NULL CHECK (total_steps >= completed_steps),
    attuned_at      timestamptz,
    PRIMARY KEY (character_id, attunement)
);
