package professions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/cageymage/fuzion/backend/internal/auth"
)

var (
	ErrNotOwner     = errors.New("character is not yours")
	ErrFromBlizzard = errors.New("specialization comes from Battle.net")
	ErrChanged      = errors.New("profession changed while saving, try again")
)

const (
	sourceBlizzard = "blizzard"
	sourceQuest    = "quest"
	sourceManual   = "manual"
)

var specializations = map[string][]string{
	"Blacksmithing":  {"Armorsmith", "Weaponsmith", "Axesmith", "Hammersmith", "Swordsmith"},
	"Engineering":    {"Gnomish", "Goblin"},
	"Leatherworking": {"Dragonscale", "Elemental", "Tribal"},
}

// parentSpecializations names the specialization each sub-specialization is a kind of.
var parentSpecializations = map[string]string{
	"Axesmith":    "Weaponsmith",
	"Hammersmith": "Weaponsmith",
	"Swordsmith":  "Weaponsmith",
}

// Blizzard names the engineering specializations after the crafter. "Gnomish Engineer" is
// the only one seen in a real Forever response; "Goblin Engineer" follows its pattern.
var blizzardSpecializations = map[string]string{
	"Gnomish Engineer": "Gnomish",
	"Goblin Engineer":  "Goblin",
}

type professionSpecialization struct {
	Profession     string
	Specialization string
}

// Blizzard's professions response never names a blacksmith's or a leatherworker's
// specialization, so their quests and recipes are the only record of it. Forever lists
// each Blacksmithing quest under two ids, the Classic one and its own, and a character who
// completed it has both. The Leatherworking quests have one id per trainer.
var specializationQuests = map[int]professionSpecialization{
	5301:  {"Blacksmithing", "Armorsmith"},
	85712: {"Blacksmithing", "Armorsmith"},
	5302:  {"Blacksmithing", "Weaponsmith"},
	82665: {"Blacksmithing", "Weaponsmith"},
	5141:  {"Leatherworking", "Dragonscale"},
	5145:  {"Leatherworking", "Dragonscale"},
	5144:  {"Leatherworking", "Elemental"},
	5146:  {"Leatherworking", "Elemental"},
	5143:  {"Leatherworking", "Tribal"},
	5148:  {"Leatherworking", "Tribal"},
}

// specializationRecipes holds the recipes only one specialization can learn, by Blizzard's
// recipe id. A crafter can have every specialization quest of a kind marked completed but
// learns only one specialization's recipes.
//
// The Blacksmithing entries are Weaponsmith sub-specialization plans, each known in guild
// data only by smiths of that sub-specialization. Dawn's Edge, the Axesmith quest reward,
// is known by no one yet, so its id and lock are unconfirmed.
//
// The Leatherworking entries come from Wowhead Forever's "Requires ... Leatherworking"
// lines. Ironfeather Breastplate, Ironfeather Shoulders and Shifting Cloak are locked too,
// but which specialization they need is not yet confirmed.
var specializationRecipes = map[int]professionSpecialization{
	9440:  {"Blacksmithing", "Axesmith"},    // Dawn's Edge
	9442:  {"Blacksmithing", "Hammersmith"}, // Enchanted Battlehammer
	9443:  {"Blacksmithing", "Swordsmith"},  // Blazing Rapier
	9445:  {"Blacksmithing", "Hammersmith"}, // Serenity
	9447:  {"Blacksmithing", "Swordsmith"},  // Corruption
	9450:  {"Blacksmithing", "Hammersmith"}, // Hammer of the Titans
	9451:  {"Blacksmithing", "Swordsmith"},  // Arcanite Champion
	9453:  {"Blacksmithing", "Swordsmith"},  // Frostguard
	9454:  {"Blacksmithing", "Hammersmith"}, // Masterwork Stormhammer
	13842: {"Blacksmithing", "Hammersmith"}, // Persuader

	5683:  {"Leatherworking", "Dragonscale"}, // Dragonscale Gauntlets
	5702:  {"Leatherworking", "Dragonscale"}, // Dragonscale Breastplate
	10760: {"Leatherworking", "Dragonscale"}, // Green Dragonscale Breastplate
	13042: {"Leatherworking", "Dragonscale"}, // Green Dragonscale Gauntlets
	10767: {"Leatherworking", "Dragonscale"}, // Green Dragonscale Leggings
	10783: {"Leatherworking", "Dragonscale"}, // Blue Dragonscale Breastplate
	13043: {"Leatherworking", "Dragonscale"}, // Blue Dragonscale Leggings
	10793: {"Leatherworking", "Dragonscale"}, // Blue Dragonscale Shoulders
	10788: {"Leatherworking", "Dragonscale"}, // Black Dragonscale Breastplate
	10808: {"Leatherworking", "Dragonscale"}, // Black Dragonscale Leggings
	10797: {"Leatherworking", "Dragonscale"}, // Black Dragonscale Shoulders
	11860: {"Leatherworking", "Dragonscale"}, // Black Dragonscale Boots
	10764: {"Leatherworking", "Dragonscale"}, // Red Dragonscale Breastplate
	12354: {"Leatherworking", "Dragonscale"}, // Chromatic Cloak
	12701: {"Leatherworking", "Dragonscale"}, // Chromatic Gauntlets

	5700:  {"Leatherworking", "Elemental"}, // Helm of Fire
	5688:  {"Leatherworking", "Elemental"}, // Gauntlets of the Sea
	10782: {"Leatherworking", "Elemental"}, // Volcanic Breastplate
	10766: {"Leatherworking", "Elemental"}, // Volcanic Leggings
	10806: {"Leatherworking", "Elemental"}, // Volcanic Shoulders
	10799: {"Leatherworking", "Elemental"}, // Living Breastplate
	10784: {"Leatherworking", "Elemental"}, // Living Leggings
	10768: {"Leatherworking", "Elemental"}, // Living Shoulders
	10785: {"Leatherworking", "Elemental"}, // Stormshroud Armor
	10774: {"Leatherworking", "Elemental"}, // Stormshroud Pants
	10796: {"Leatherworking", "Elemental"}, // Stormshroud Shoulders
	13416: {"Leatherworking", "Elemental"}, // Stormshroud Gloves
	12703: {"Leatherworking", "Elemental"}, // Molten Belt
	11859: {"Leatherworking", "Elemental"}, // Molten Helm
	55349: {"Leatherworking", "Elemental"}, // Invulnerable Mail
	55346: {"Leatherworking", "Elemental"}, // Storm Gauntlets

	5684:  {"Leatherworking", "Tribal"}, // Wolfshead Helm
	5701:  {"Leatherworking", "Tribal"}, // Feathered Breastplate
	12702: {"Leatherworking", "Tribal"}, // Corehound Belt
	11858: {"Leatherworking", "Tribal"}, // Corehound Boots
	10773: {"Leatherworking", "Tribal"}, // Frostsaber Boots
	10794: {"Leatherworking", "Tribal"}, // Frostsaber Gloves
	10780: {"Leatherworking", "Tribal"}, // Frostsaber Leggings
	10809: {"Leatherworking", "Tribal"}, // Frostsaber Tunic
	10787: {"Leatherworking", "Tribal"}, // Chimeric Vest
	10770: {"Leatherworking", "Tribal"}, // Chimeric Boots
	10763: {"Leatherworking", "Tribal"}, // Chimeric Gloves
	10779: {"Leatherworking", "Tribal"}, // Chimeric Leggings
	10789: {"Leatherworking", "Tribal"}, // Devilsaur Gauntlets
	10798: {"Leatherworking", "Tribal"}, // Devilsaur Leggings
	10775: {"Leatherworking", "Tribal"}, // Warbear Harness
	10786: {"Leatherworking", "Tribal"}, // Warbear Woolies
	12355: {"Leatherworking", "Tribal"}, // Hide of the Wild
	55347: {"Leatherworking", "Tribal"}, // Helm of the Great Chief
	55344: {"Leatherworking", "Tribal"}, // Wildthorn Mail
}

// The specialization quests cannot be taken below this skill, so a character under it has
// none worth asking Blizzard for.
const specializationQuestMinSkill = 200

// specializationFromBlizzard returns false when the site does not know the name.
func specializationFromBlizzard(profession, reported string) (string, bool) {
	name := reported
	if mapped, ok := blizzardSpecializations[reported]; ok {
		name = mapped
	}
	return name, slices.Contains(specializations[profession], name)
}

// SetSpecializationRequest keeps the value raw so that a missing field can be told from
// null, which clears the specialization.
type SetSpecializationRequest struct {
	Specialization json.RawMessage `json:"specialization"`
}

func (s *Service) SetSpecialization(ctx context.Context, user auth.User, id uuid.UUID, req SetSpecializationRequest) (Profession, error) {
	target, err := s.repo.specializationTarget(ctx, id)
	if err != nil {
		return Profession{}, fmt.Errorf("set specialization of %s: %w", id, err)
	}
	owned := target.OwnerID != nil && *target.OwnerID == user.ID
	if !owned && !user.HasOfficerAccess() {
		return Profession{}, ErrNotOwner
	}

	specialization, err := parseSpecialization(target.Profession, req.Specialization)
	if err != nil {
		return Profession{}, err
	}
	if target.Source != nil && *target.Source == sourceBlizzard {
		return Profession{}, ErrFromBlizzard
	}
	updated, err := s.repo.setManualSpecialization(ctx, id, target.Profession, specialization)
	if err != nil {
		return Profession{}, fmt.Errorf("set specialization of %s: %w", id, err)
	}
	return updated, nil
}

func parseSpecialization(profession string, raw json.RawMessage) (*string, error) {
	var specialization *string
	if len(raw) == 0 || json.Unmarshal(raw, &specialization) != nil {
		return nil, &ValidationError{Field: "specialization", Problem: "must be a string or null"}
	}
	if specialization == nil {
		return nil, nil
	}
	valid := specializations[profession]
	if len(valid) == 0 {
		return nil, &ValidationError{Field: "specialization", Problem: profession + " has none to choose from"}
	}
	if !slices.Contains(valid, *specialization) {
		return nil, &ValidationError{Field: "specialization", Problem: "must be one of " + strings.Join(valid, ", ")}
	}
	return specialization, nil
}

type specializationTarget struct {
	Profession string     `db:"profession"`
	Source     *string    `db:"specialization_source"`
	OwnerID    *uuid.UUID `db:"user_id"`
}

func (r *Repo) specializationTarget(ctx context.Context, id uuid.UUID) (specializationTarget, error) {
	const query = `
		SELECT p.profession, p.specialization_source, c.user_id
		FROM professions p
		JOIN characters c ON c.id = p.character_id
		WHERE p.id = $1`

	var target specializationTarget
	if err := r.db.GetContext(ctx, &target, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return specializationTarget{}, ErrNotFound
		}
		return specializationTarget{}, fmt.Errorf("select profession: %w", err)
	}
	return target, nil
}

// setManualSpecialization writes only while the row is still the profession the value was
// checked against and no sync has stored a Blizzard value. Clearing keeps the 'manual'
// source so the sync does not fill the specialization back in from quests.
func (r *Repo) setManualSpecialization(ctx context.Context, id uuid.UUID, profession string, specialization *string) (Profession, error) {
	const query = `
		WITH p AS (
			UPDATE professions SET
				specialization        = $3::text,
				specialization_source = '` + sourceManual + `'
			WHERE id = $1 AND profession = $2
			  AND specialization_source IS DISTINCT FROM '` + sourceBlizzard + `'
			RETURNING id, character_id, profession, skill_level, specialization, specialization_source
		)
		SELECT ` + selectColumns + `
		FROM p
		JOIN characters c ON c.id = p.character_id`

	var updated row
	if err := r.db.GetContext(ctx, &updated, query, id, profession, specialization); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Profession{}, ErrChanged
		}
		return Profession{}, fmt.Errorf("write specialization: %w", err)
	}
	return updated.toProfession(), nil
}

func (h *Handler) setSpecialization(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req SetSpecializationRequest
	if !decodeBody(w, r, &req) {
		return
	}

	user, _ := auth.UserFrom(r.Context())
	updated, err := h.service.SetSpecialization(r.Context(), user, id, req)
	if err != nil {
		writeError(w, r, "set specialization", err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
