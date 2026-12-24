package attunements

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

func (r *Repo) syncableCharacters(ctx context.Context) ([]syncableCharacter, error) {
	const charactersQuery = `
		SELECT id, name, secondary_name, level FROM characters
		WHERE left_guild_at IS NULL AND secondary_name <> '` + placeholderSecondaryName + `'
		  AND level >= $1
		ORDER BY name, secondary_name`
	const attunedQuery = `
		SELECT character_id, attunement FROM character_attunements WHERE attuned_at IS NOT NULL`

	var characters []syncableCharacter
	if err := r.db.SelectContext(ctx, &characters, charactersQuery, lowestMinLevel()); err != nil {
		return nil, fmt.Errorf("select characters to sync attunements for: %w", err)
	}
	var attuned []struct {
		CharacterID uuid.UUID `db:"character_id"`
		Attunement  string    `db:"attunement"`
	}
	if err := r.db.SelectContext(ctx, &attuned, attunedQuery); err != nil {
		return nil, fmt.Errorf("select stored attunements: %w", err)
	}
	byCharacter := map[uuid.UUID][]string{}
	for _, a := range attuned {
		byCharacter[a.CharacterID] = append(byCharacter[a.CharacterID], a.Attunement)
	}
	for i := range characters {
		characters[i].Attuned = byCharacter[characters[i].ID]
	}
	return characters, nil
}

// recordProgress never moves a stored attunement backwards: a completed quest stays
// completed, so fewer steps than stored means Blizzard's list is missing something.
func (r *Repo) recordProgress(ctx context.Context, characterID uuid.UUID, key string, p progress, now time.Time) error {
	const upsert = `
		INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps, attuned_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (character_id, attunement) DO UPDATE SET
			completed_steps = CASE WHEN EXCLUDED.completed_steps > character_attunements.completed_steps
				THEN EXCLUDED.completed_steps ELSE character_attunements.completed_steps END,
			total_steps = CASE WHEN EXCLUDED.completed_steps > character_attunements.completed_steps
				THEN EXCLUDED.total_steps ELSE character_attunements.total_steps END,
			attuned_at = COALESCE(character_attunements.attuned_at, EXCLUDED.attuned_at)`

	var attunedAt *time.Time
	if p.Attuned {
		attunedAt = &now
	}
	if _, err := r.db.ExecContext(ctx, upsert, characterID, key, p.CompletedSteps, p.TotalSteps, attunedAt); err != nil {
		return fmt.Errorf("upsert attunement %q: %w", key, err)
	}
	return nil
}
