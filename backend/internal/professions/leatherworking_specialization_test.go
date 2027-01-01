package professions_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/testutil"
)

const terrorskullLeatherworking = "b3333333-3333-3333-3333-333333333333"

const (
	dragonscaleQuest = 5145
	elementalQuest   = 5146
	tribalQuest      = 5148
)

var (
	blackDragonscaleBreastplate = fakeRecipe{10788, "Black Dragonscale Breastplate"}
	dragonscaleGauntlets        = fakeRecipe{5683, "Dragonscale Gauntlets"}
	volcanicBreastplate         = fakeRecipe{10782, "Volcanic Breastplate"}
	devilsaurGauntlets          = fakeRecipe{10789, "Devilsaur Gauntlets"}
	ironfeatherLeggings         = fakeRecipe{55073, "Ironfeather Leggings"}
	heavyArmorKit               = fakeRecipe{2199, "Heavy Armor Kit"}
)

type fakeCrafter struct {
	srv         *httptest.Server
	questsAsked *int
}

func newFakeBlizzardLeatherworker(t *testing.T, recipes []fakeRecipe, questStatus int, completed ...int) fakeCrafter {
	t.Helper()
	return newFakeBlizzardCrafter(t, "Leatherworking", recipes, questStatus, completed...)
}

// newFakeBlizzardCrafter serves Terrorskull as a skill 300 crafter with no specialization in
// the professions response, as Forever does. Completed quests answer with questStatus,
// listing the given ids when it is 200.
func newFakeBlizzardCrafter(t *testing.T, profession string, recipes []fakeRecipe, questStatus int, completed ...int) fakeCrafter {
	t.Helper()

	questsAsked := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"access_token": "app-token"})
	})
	mux.HandleFunc("GET /profile/wow/character/terrorskull-gloomstep/professions", func(w http.ResponseWriter, r *http.Request) {
		known := []map[string]any{}
		for _, recipe := range recipes {
			known = append(known, map[string]any{"id": recipe.id, "name": recipe.name})
		}
		crafting := map[string]any{
			"profession": map[string]any{"name": profession},
			"tiers":      []map[string]any{{"skill_points": 300, "known_recipes": known}},
		}
		json.NewEncoder(w).Encode(map[string]any{"primaries": []any{crafting}, "secondaries": []any{}})
	})
	mux.HandleFunc("GET /profile/wow/character/terrorskull-gloomstep/quests/completed", func(w http.ResponseWriter, r *http.Request) {
		questsAsked++
		if questStatus != http.StatusOK {
			http.Error(w, "blizzard says no", questStatus)
			return
		}
		quests := []map[string]any{}
		for _, id := range completed {
			quests = append(quests, map[string]any{"id": id, "name": "Quest"})
		}
		json.NewEncoder(w).Encode(map[string]any{"quests": quests})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return fakeCrafter{srv: srv, questsAsked: &questsAsked}
}

func seedLeatherworker(db *sqlx.DB) {
	db.MustExec(syncCharacters)
	db.MustExec(`
		INSERT INTO professions (id, character_id, profession, skill_level)
		VALUES ($1, '11111111-1111-1111-1111-111111111111', 'Leatherworking', 300)`, terrorskullLeatherworking)
}

func TestSyncBlizzardProfessions_StoresTheSpecializationFromRecipes_WhenTheLeatherworkerKnowsItsLockedRecipe(t *testing.T) {
	tests := []struct {
		name           string
		recipes        []fakeRecipe
		specialization string
	}{
		{"dragonscale", []fakeRecipe{heavyArmorKit, blackDragonscaleBreastplate, dragonscaleGauntlets, ironfeatherLeggings}, "Dragonscale"},
		{"elemental", []fakeRecipe{heavyArmorKit, volcanicBreastplate}, "Elemental"},
		{"tribal", []fakeRecipe{heavyArmorKit, devilsaurGauntlets}, "Tribal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// given a leatherworker who completed every specialization quest and knows one specialization's locked recipes
			db := testutil.DB(t)
			seedLeatherworker(db)
			blizzard := newFakeBlizzardLeatherworker(t, tt.recipes, http.StatusOK, dragonscaleQuest, elementalQuest, tribalQuest)

			// when the professions sync runs
			err := runProfessionsSync(db, blizzard.srv)

			// then I expect that specialization stored as a quest value
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if diff := cmp.Diff(storedSpecialization{ptr(tt.specialization), ptr("quest")}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
				t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSyncBlizzardProfessions_StoresNoSpecialization_WhenTheLeatherworkerKnowsLockedRecipesFromTwoSpecializations(t *testing.T) {
	// given a Dragonscale value from an earlier sync on a leatherworker who now knows Dragonscale and Tribal locked recipes
	db := testutil.DB(t)
	seedLeatherworker(db)
	setSpecialization(db, terrorskullLeatherworking, "Dragonscale", "quest")
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{dragonscaleGauntlets, devilsaurGauntlets}, http.StatusOK, dragonscaleQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect no specialization, since the recipes do not say which one is current
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_ClearsTheQuestSpecialization_WhenLockedRecipesNameTwoSpecializationsButCompletedQuestsFail(t *testing.T) {
	// given a Dragonscale value from an earlier sync on a leatherworker who now knows Dragonscale and Tribal locked recipes, and whose completed quests Blizzard answers with a server error
	db := testutil.DB(t)
	seedLeatherworker(db)
	setSpecialization(db, terrorskullLeatherworking, "Dragonscale", "quest")
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{dragonscaleGauntlets, devilsaurGauntlets}, http.StatusInternalServerError)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect the Dragonscale value cleared, since the recipes settle it without the quests
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_DoesNotAskForQuests_WhenTheLeatherworkersLockedRecipesSettleTheSpecialization(t *testing.T) {
	// given a leatherworker who knows a Tribal locked recipe
	db := testutil.DB(t)
	seedLeatherworker(db)
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{heavyArmorKit, devilsaurGauntlets}, http.StatusOK, tribalQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Blizzard never asked for the completed quests
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if *blizzard.questsAsked != 0 {
		t.Errorf("completed quests asked for %d times, want 0", *blizzard.questsAsked)
	}
}

func TestSyncBlizzardProfessions_StoresNoSpecialization_WhenTheLeatherworkerCompletedEveryQuestButKnowsNoLockedRecipe(t *testing.T) {
	// given a leatherworker who completed every specialization quest and knows only recipes open to all
	db := testutil.DB(t)
	seedLeatherworker(db)
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{heavyArmorKit, ironfeatherLeggings}, http.StatusOK, dragonscaleQuest, elementalQuest, tribalQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect no specialization
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_StoresTribalFromQuests_WhenTheLeatherworkerCompletedOnlyTheTribalQuest(t *testing.T) {
	// given a leatherworker who completed only the Tribal quest and knows no locked recipe yet
	db := testutil.DB(t)
	seedLeatherworker(db)
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{heavyArmorKit}, http.StatusOK, unrelatedQuest, tribalQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Tribal stored as a quest value
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Tribal"), ptr("quest")}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_StoresTheSpecializationFromRecipes_WhenTheOnlyQuestNamesAnother(t *testing.T) {
	// given a leatherworker who completed only the Tribal quest but knows a Dragonscale locked recipe
	db := testutil.DB(t)
	seedLeatherworker(db)
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{dragonscaleGauntlets}, http.StatusOK, tribalQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Dragonscale stored as a quest value
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Dragonscale"), ptr("quest")}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_StoresTheSpecializationFromRecipes_WhenCompletedQuestsFail(t *testing.T) {
	// given a leatherworker who knows a Tribal locked recipe and whose completed quests Blizzard answers with a server error
	db := testutil.DB(t)
	seedLeatherworker(db)
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{devilsaurGauntlets}, http.StatusInternalServerError)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Tribal stored as a quest value
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Tribal"), ptr("quest")}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_KeepsTheManualSpecialization_WhenTheLeatherworkersRecipesNameAnother(t *testing.T) {
	// given an Elemental specialization set by hand on a leatherworker who knows a Tribal locked recipe
	db := testutil.DB(t)
	seedLeatherworker(db)
	setSpecialization(db, terrorskullLeatherworking, "Elemental", "manual")
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{devilsaurGauntlets}, http.StatusOK, tribalQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect the manual value untouched
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Elemental"), ptr("manual")}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_KeepsNoSpecialization_WhenSomeoneClearedTheLeatherworkersByHand(t *testing.T) {
	// given a leatherworker who knows a Tribal locked recipe but whose specialization was cleared by hand
	db := testutil.DB(t)
	seedLeatherworker(db)
	setNoSpecializationByHand(db, terrorskullLeatherworking)
	blizzard := newFakeBlizzardLeatherworker(t, []fakeRecipe{devilsaurGauntlets}, http.StatusOK, tribalQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect it still cleared
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{nil, ptr("manual")}, specializationOf(t, db, terrorskullLeatherworking)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}
