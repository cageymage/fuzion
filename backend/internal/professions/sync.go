package professions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/blizzard"
	"github.com/cageymage/fuzion/backend/internal/synclog"
)

const blizzardSyncSource = "blizzard-professions"

// Characters imported before the roster sync read surnames still carry this secondary
// name, which gives no Blizzard slug to ask about.
const placeholderSecondaryName = "Unset"

type BlizzardProfessions interface {
	CharacterProfessions(ctx context.Context, characterSlug string) ([]blizzard.CharacterProfession, error)
	CompletedQuests(ctx context.Context, characterSlug string) ([]int, error)
}

type SyncBlizzardProfessions struct {
	repo     *Repo
	blizzard BlizzardProfessions
	syncLog  *synclog.Repo
}

func NewSyncBlizzardProfessions(repo *Repo, client BlizzardProfessions, syncLog *synclog.Repo) *SyncBlizzardProfessions {
	return &SyncBlizzardProfessions{repo: repo, blizzard: client, syncLog: syncLog}
}

func (j *SyncBlizzardProfessions) Run(ctx context.Context) error {
	message, err := j.sync(ctx)
	if err != nil {
		if logErr := j.syncLog.Record(ctx, blizzardSyncSource, synclog.StatusError, err.Error()); logErr != nil {
			return errors.Join(err, logErr)
		}
		return err
	}
	return j.syncLog.Record(ctx, blizzardSyncSource, synclog.StatusOK, message)
}

func (j *SyncBlizzardProfessions) sync(ctx context.Context) (string, error) {
	characters, err := j.repo.syncableCharacters(ctx)
	if err != nil {
		return "", err
	}

	stored, notFound, questsFailed := 0, 0, 0
	for _, c := range characters {
		slug := strings.ToLower(c.Name) + "-" + strings.ToLower(c.SecondaryName)
		known, err := j.blizzard.CharacterProfessions(ctx, slug)
		if errors.Is(err, blizzard.ErrNotFound) {
			slog.Warn("blizzard has no professions for character", "character", slug)
			notFound++
			continue
		}
		if err != nil {
			return "", fmt.Errorf("ask blizzard for the professions of %s: %w", slug, err)
		}
		fromRecipes, settledByRecipes := recipeSpecializations(slug, known)
		fromQuests, questsKnown := j.questSpecializations(ctx, slug, known, settledByRecipes)
		if !questsKnown {
			questsFailed++
		}
		detected := maps.Clone(fromRecipes)
		maps.Copy(detected, fromQuests)
		if err := j.repo.upsertFromBlizzard(ctx, c.ID, known, detected, questsKnown, settledByRecipes); err != nil {
			return "", fmt.Errorf("store professions of %s: %w", slug, err)
		}
		stored += len(known)
	}
	message := fmt.Sprintf("%d characters: %d professions stored, %d not found", len(characters), stored, notFound)
	if questsFailed > 0 {
		message += fmt.Sprintf(", %d quest lookups failed", questsFailed)
	}
	return message, nil
}

// recipeSpecializations maps each profession to the specialization its known locked recipes
// name, and returns every profession those recipes settle. Unlearning a profession drops its
// recipes, so they show the current choice over any quest. Locked recipes from more than one
// specialization settle the profession with the parent they all share, or with none.
func recipeSpecializations(slug string, known []blizzard.CharacterProfession) (map[string]string, map[string]bool) {
	var matches []professionSpecialization
	for _, p := range known {
		for _, recipe := range p.Recipes {
			if locked, ok := specializationRecipes[recipe.ID]; ok && locked.Profession == p.Name {
				matches = append(matches, locked)
			}
		}
	}
	found, ambiguous := singleSpecializations(matches)
	settled := map[string]bool{}
	for profession := range found {
		settled[profession] = true
	}
	for _, profession := range ambiguous {
		slog.Warn("character knows recipes for more than one specialization", "character", slug, "profession", profession)
		settled[profession] = true
		if parent, ok := sharedParent(matches, profession); ok {
			found[profession] = parent
		}
	}
	return found, settled
}

// sharedParent returns false unless every match for the profession is a sub-specialization
// of the same parent.
func sharedParent(matches []professionSpecialization, profession string) (string, bool) {
	parent := ""
	for _, m := range matches {
		if m.Profession != profession {
			continue
		}
		p, ok := parentSpecializations[m.Specialization]
		if !ok || (parent != "" && p != parent) {
			return "", false
		}
		parent = p
	}
	return parent, parent != ""
}

// questSpecializations maps each profession the recipes did not settle to the specialization
// its completed quest names. Blizzard is only asked when such a profession could have one it
// did not report. It returns false when Blizzard could not say: the quests only fill in a
// specialization, so a failed lookup must not stop the professions themselves from being
// stored.
func (j *SyncBlizzardProfessions) questSpecializations(ctx context.Context, slug string, known []blizzard.CharacterProfession, settledByRecipes map[string]bool) (map[string]string, bool) {
	needsQuests := func(p blizzard.CharacterProfession) bool {
		return !settledByRecipes[p.Name] && mayHaveQuestSpecialization(p)
	}
	if !slices.ContainsFunc(known, needsQuests) {
		return nil, true
	}
	completed, err := j.blizzard.CompletedQuests(ctx, slug)
	if err != nil {
		slog.Warn("could not read completed quests for character", "character", slug, "error", err)
		return nil, false
	}

	var matches []professionSpecialization
	for _, id := range completed {
		if quest, ok := specializationQuests[id]; ok && !settledByRecipes[quest.Profession] {
			matches = append(matches, quest)
		}
	}
	// A blacksmith who switched has completed both quests, and the list does not say which
	// came last. A leatherworker can complete all three and still pick only one.
	found, ambiguous := singleSpecializations(matches)
	for _, profession := range ambiguous {
		slog.Warn("character completed quests for more than one specialization", "character", slug, "profession", profession)
	}
	return found, true
}

// singleSpecializations returns the specialization of each profession the matches name
// only one specialization for, and the professions they name more than one for.
func singleSpecializations(matches []professionSpecialization) (map[string]string, []string) {
	found := map[string]string{}
	ambiguous := map[string]bool{}
	for _, m := range matches {
		if previous, seen := found[m.Profession]; seen && previous != m.Specialization {
			ambiguous[m.Profession] = true
		}
		found[m.Profession] = m.Specialization
	}
	for profession := range ambiguous {
		delete(found, profession)
	}
	return found, slices.Sorted(maps.Keys(ambiguous))
}

func mayHaveQuestSpecialization(p blizzard.CharacterProfession) bool {
	if p.Specialization != "" || p.SkillPoints < specializationQuestMinSkill {
		return false
	}
	for _, quest := range specializationQuests {
		if quest.Profession == p.Name {
			return true
		}
	}
	return false
}

type syncableCharacter struct {
	ID            uuid.UUID `db:"id"`
	Name          string    `db:"name"`
	SecondaryName string    `db:"secondary_name"`
}

func (r *Repo) syncableCharacters(ctx context.Context) ([]syncableCharacter, error) {
	const query = `
		SELECT id, name, secondary_name FROM characters
		WHERE left_guild_at IS NULL AND secondary_name <> '` + placeholderSecondaryName + `'
		ORDER BY name, secondary_name`

	var characters []syncableCharacter
	if err := r.db.SelectContext(ctx, &characters, query); err != nil {
		return nil, fmt.Errorf("select characters to sync professions for: %w", err)
	}
	return characters, nil
}

// upsertFromBlizzard lets Blizzard win for the professions it reports; professions it
// does not report are left as an officer set them. A specialization Blizzard reports
// replaces the stored one. One detected from quests or locked recipes, stored as a quest
// value, or none, replaces it unless someone set it by hand. When the quests could not be
// read, a stored quest value is kept rather than cleared, unless the recipes settled it.
func (r *Repo) upsertFromBlizzard(ctx context.Context, characterID uuid.UUID, known []blizzard.CharacterProfession, detected map[string]string, questsKnown bool, settledByRecipes map[string]bool) error {
	const keepStored = `(professions.specialization_source = '` + sourceManual + `'
				AND EXCLUDED.specialization_source IS DISTINCT FROM '` + sourceBlizzard + `')
			OR (NOT $7::boolean AND professions.specialization_source = '` + sourceQuest + `'
				AND EXCLUDED.specialization_source IS NULL)`
	const upsert = `
		INSERT INTO professions (id, character_id, profession, skill_level, specialization, specialization_source)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (character_id, profession) DO UPDATE SET
			skill_level = EXCLUDED.skill_level,
			specialization = CASE WHEN ` + keepStored + `
				THEN professions.specialization ELSE EXCLUDED.specialization END,
			specialization_source = CASE WHEN ` + keepStored + `
				THEN professions.specialization_source ELSE EXCLUDED.specialization_source END`

	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin professions upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op once committed

	for _, p := range known {
		specialization, source := storedSpecialization(characterID, p, detected)
		if _, err := tx.ExecContext(ctx, upsert, uuid.New(), characterID, p.Name, p.SkillPoints, specialization, source, questsKnown || settledByRecipes[p.Name]); err != nil {
			return fmt.Errorf("upsert profession %q: %w", p.Name, err)
		}
		if err := replaceRecipes(ctx, tx, characterID, p); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit professions upsert: %w", err)
	}
	return nil
}

// storedSpecialization returns the specialization to store and its source, both nil when
// there is none.
func storedSpecialization(characterID uuid.UUID, p blizzard.CharacterProfession, detected map[string]string) (*string, *string) {
	if reported := reportedSpecialization(characterID, p); reported != nil {
		return reported, new(sourceBlizzard)
	}
	if name, ok := detected[p.Name]; ok {
		return &name, new(sourceQuest)
	}
	return nil, nil
}

func reportedSpecialization(characterID uuid.UUID, p blizzard.CharacterProfession) *string {
	if p.Specialization == "" {
		return nil
	}
	name, ok := specializationFromBlizzard(p.Name, p.Specialization)
	if !ok {
		slog.Warn("blizzard reports an unknown specialization", "character_id", characterID, "profession", p.Name, "specialization", p.Specialization)
		return nil
	}
	return &name
}

// replaceRecipes makes the character's recipes for one profession match what Blizzard
// lists. Forever lists the profession itself ("Skinning", "Fishing") among its recipes;
// it is not something to craft, so it is left out.
func replaceRecipes(ctx context.Context, tx *sqlx.Tx, characterID uuid.UUID, p blizzard.CharacterProfession) error {
	const upsertRecipe = `
		INSERT INTO recipes (id, profession, name) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET profession = EXCLUDED.profession, name = EXCLUDED.name`
	const link = `
		INSERT INTO character_recipes (character_id, recipe_id) VALUES ($1, $2)
		ON CONFLICT DO NOTHING`
	const forget = `
		DELETE FROM character_recipes
		WHERE character_id = $1
		  AND recipe_id IN (SELECT id FROM recipes WHERE profession = $2)
		  AND NOT (recipe_id = ANY($3::int[]))`

	ids := []int32{}
	for _, recipe := range p.Recipes {
		if recipe.Name == p.Name {
			continue
		}
		if _, err := tx.ExecContext(ctx, upsertRecipe, recipe.ID, p.Name, recipe.Name); err != nil {
			return fmt.Errorf("upsert recipe %q: %w", recipe.Name, err)
		}
		if _, err := tx.ExecContext(ctx, link, characterID, recipe.ID); err != nil {
			return fmt.Errorf("link recipe %q: %w", recipe.Name, err)
		}
		ids = append(ids, int32(recipe.ID))
	}
	if _, err := tx.ExecContext(ctx, forget, characterID, p.Name, ids); err != nil {
		return fmt.Errorf("forget dropped %s recipes: %w", p.Name, err)
	}
	return nil
}
