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

const terrorskullBlacksmithing = "b2222222-2222-2222-2222-222222222222"

const (
	armorsmithQuest         = 5301
	armorsmithForeverQuest  = 85712
	weaponsmithQuest        = 5302
	weaponsmithForeverQuest = 82665
	unrelatedQuest          = 736
)

type fakeBlacksmith struct {
	srv         *httptest.Server
	questsAsked *int
}

// newFakeBlizzardBlacksmith serves Terrorskull as a blacksmith with no specialization in the
// professions response, as Forever does. Completed quests answer with questStatus, listing
// the given ids when it is 200.
func newFakeBlizzardBlacksmith(t *testing.T, skill int, questStatus int, completed ...int) fakeBlacksmith {
	t.Helper()

	questsAsked := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"access_token": "app-token"})
	})
	mux.HandleFunc("GET /profile/wow/character/terrorskull-gloomstep/professions", func(w http.ResponseWriter, r *http.Request) {
		blacksmithing := map[string]any{
			"profession": map[string]any{"name": "Blacksmithing"},
			"tiers":      []map[string]any{{"skill_points": skill, "known_recipes": []any{}}},
		}
		json.NewEncoder(w).Encode(map[string]any{"primaries": []any{blacksmithing}, "secondaries": []any{}})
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
	return fakeBlacksmith{srv: srv, questsAsked: &questsAsked}
}

func seedBlacksmith(db *sqlx.DB) {
	db.MustExec(syncCharacters)
	db.MustExec(`
		INSERT INTO professions (id, character_id, profession, skill_level)
		VALUES ($1, '11111111-1111-1111-1111-111111111111', 'Blacksmithing', 225)`, terrorskullBlacksmithing)
}

func setNoSpecializationByHand(db *sqlx.DB, professionID string) {
	db.MustExec(`UPDATE professions SET specialization = NULL, specialization_source = 'manual' WHERE id = $1`, professionID)
}

func TestSyncBlizzardProfessions_StoresWeaponsmithFromQuests_WhenTheBlacksmithCompletedTheWeaponsmithQuest(t *testing.T) {
	// given a blacksmith who completed The Way of the Weaponsmith
	db := testutil.DB(t)
	seedBlacksmith(db)
	blizzard := newFakeBlizzardBlacksmith(t, 225, http.StatusOK, unrelatedQuest, weaponsmithForeverQuest, weaponsmithQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Weaponsmith stored as a quest value
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Weaponsmith"), ptr("quest")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_StoresArmorsmithFromQuests_WhenOnlyTheForeverQuestIDIsListed(t *testing.T) {
	// given a blacksmith whose completed quests list only Forever's id for The Art of the Armorsmith
	db := testutil.DB(t)
	seedBlacksmith(db)
	blizzard := newFakeBlizzardBlacksmith(t, 225, http.StatusOK, armorsmithForeverQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Armorsmith stored as a quest value
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Armorsmith"), ptr("quest")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_KeepsTheManualSpecialization_WhenTheQuestsNameAnother(t *testing.T) {
	// given an Armorsmith specialization set by hand on a blacksmith who completed the Weaponsmith quest
	db := testutil.DB(t)
	seedBlacksmith(db)
	setSpecialization(db, terrorskullBlacksmithing, "Armorsmith", "manual")
	blizzard := newFakeBlizzardBlacksmith(t, 225, http.StatusOK, weaponsmithQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect the manual value untouched
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Armorsmith"), ptr("manual")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_KeepsNoSpecialization_WhenSomeoneClearedItByHand(t *testing.T) {
	// given a blacksmith who completed the Weaponsmith quest but whose specialization was cleared by hand
	db := testutil.DB(t)
	seedBlacksmith(db)
	setNoSpecializationByHand(db, terrorskullBlacksmithing)
	blizzard := newFakeBlizzardBlacksmith(t, 225, http.StatusOK, weaponsmithQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect it still cleared
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{nil, ptr("manual")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_ClearsTheQuestSpecialization_WhenTheBlacksmithCompletedBothQuests(t *testing.T) {
	// given a Weaponsmith value from an earlier sync on a blacksmith who has since completed the Armorsmith quest too
	db := testutil.DB(t)
	seedBlacksmith(db)
	setSpecialization(db, terrorskullBlacksmithing, "Weaponsmith", "quest")
	blizzard := newFakeBlizzardBlacksmith(t, 225, http.StatusOK, weaponsmithQuest, armorsmithQuest)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect no specialization, since the quests do not say which one is current
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_DoesNotAskForQuests_WhenBlacksmithingIsBelowTheSpecializationSkill(t *testing.T) {
	// given a blacksmith at skill 199, too low to have taken a specialization quest
	db := testutil.DB(t)
	seedBlacksmith(db)
	blizzard := newFakeBlizzardBlacksmith(t, 199, http.StatusOK, weaponsmithQuest)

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

func TestSyncBlizzardProfessions_KeepsTheQuestSpecialization_WhenBlizzardHasNoCompletedQuests(t *testing.T) {
	// given a Weaponsmith value from an earlier sync on a blacksmith whose completed quests Blizzard now answers with 404
	db := testutil.DB(t)
	seedBlacksmith(db)
	setSpecialization(db, terrorskullBlacksmithing, "Weaponsmith", "quest")
	blizzard := newFakeBlizzardBlacksmith(t, 240, http.StatusNotFound)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect the quest value kept
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Weaponsmith"), ptr("quest")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_KeepsTheQuestSpecialization_WhenCompletedQuestsFail(t *testing.T) {
	// given a Weaponsmith value from an earlier sync on a blacksmith whose completed quests Blizzard answers with a server error
	db := testutil.DB(t)
	seedBlacksmith(db)
	setSpecialization(db, terrorskullBlacksmithing, "Weaponsmith", "quest")
	blizzard := newFakeBlizzardBlacksmith(t, 240, http.StatusInternalServerError)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect the quest value kept
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Weaponsmith"), ptr("quest")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_StoresTheSkillLevel_WhenCompletedQuestsFail(t *testing.T) {
	// given a blacksmith now at skill 240 whose completed quests Blizzard answers with a server error
	db := testutil.DB(t)
	seedBlacksmith(db)
	blizzard := newFakeBlizzardBlacksmith(t, 240, http.StatusInternalServerError)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect the new skill level stored
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff([]syncedProfession{{"Terrorskull", "Blacksmithing", 240}}, syncedProfessions(t, db)); diff != "" {
		t.Errorf("unexpected professions (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_CountsFailedQuestLookupsInTheSyncLog_WhenCompletedQuestsFail(t *testing.T) {
	// given a blacksmith whose completed quests Blizzard answers with a server error, and a second character Blizzard does not know
	db := testutil.DB(t)
	seedBlacksmith(db)
	blizzard := newFakeBlizzardBlacksmith(t, 225, http.StatusInternalServerError)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect an ok entry that counts the failed quest lookup
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	wantLog := []syncLogEntry{{Source: "blizzard-professions", Status: "ok", Message: "2 characters: 1 professions stored, 1 not found, 1 quest lookups failed"}}
	if diff := cmp.Diff(wantLog, syncLogEntries(t, db)); diff != "" {
		t.Errorf("unexpected sync log (-want +got):\n%s", diff)
	}
}
