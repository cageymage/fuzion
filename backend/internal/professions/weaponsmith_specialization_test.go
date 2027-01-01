package professions_test

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/cageymage/fuzion/backend/internal/testutil"
)

var (
	blazingRapier         = fakeRecipe{9443, "Blazing Rapier"}
	enchantedBattlehammer = fakeRecipe{9442, "Enchanted Battlehammer"}
	dawnsEdge             = fakeRecipe{9440, "Dawn's Edge"}
	frostguard            = fakeRecipe{9453, "Frostguard"}
)

func TestSyncBlizzardProfessions_StoresTheSubSpecialization_WhenTheWeaponsmithKnowsItsLockedRecipe(t *testing.T) {
	tests := []struct {
		name           string
		recipe         fakeRecipe
		specialization string
	}{
		{"swordsmith", blazingRapier, "Swordsmith"},
		{"swordsmith trainer plan", frostguard, "Swordsmith"},
		{"hammersmith", enchantedBattlehammer, "Hammersmith"},
		{"axesmith", dawnsEdge, "Axesmith"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// given a weaponsmith who knows one sub-specialization's locked recipe
			db := testutil.DB(t)
			seedBlacksmith(db)
			blizzard := newFakeBlizzardCrafter(t, "Blacksmithing", []fakeRecipe{tt.recipe}, http.StatusOK, weaponsmithQuest)

			// when the professions sync runs
			err := runProfessionsSync(db, blizzard.srv)

			// then I expect that sub-specialization stored as a quest value
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if diff := cmp.Diff(storedSpecialization{ptr(tt.specialization), ptr("quest")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
				t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSyncBlizzardProfessions_StoresWeaponsmith_WhenTheBlacksmithKnowsLockedRecipesFromTwoSubSpecializations(t *testing.T) {
	// given a Swordsmith value from an earlier sync on a blacksmith who now knows Swordsmith and Axesmith locked recipes
	db := testutil.DB(t)
	seedBlacksmith(db)
	setSpecialization(db, terrorskullBlacksmithing, "Swordsmith", "quest")
	blizzard := newFakeBlizzardCrafter(t, "Blacksmithing", []fakeRecipe{blazingRapier, dawnsEdge}, http.StatusOK)

	// when the professions sync runs
	err := runProfessionsSync(db, blizzard.srv)

	// then I expect Weaponsmith with no sub-specialization
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if diff := cmp.Diff(storedSpecialization{ptr("Weaponsmith"), ptr("quest")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
		t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardProfessions_KeepsTheManualSpecialization_WhenARecipeNamesASubSpecialization(t *testing.T) {
	tests := []struct {
		name   string
		manual string
	}{
		{"another sub-specialization", "Hammersmith"},
		{"plain weaponsmith", "Weaponsmith"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// given a specialization set by hand on a blacksmith who knows a Swordsmith recipe
			db := testutil.DB(t)
			seedBlacksmith(db)
			setSpecialization(db, terrorskullBlacksmithing, tt.manual, "manual")
			blizzard := newFakeBlizzardCrafter(t, "Blacksmithing", []fakeRecipe{blazingRapier}, http.StatusOK, weaponsmithQuest)

			// when the professions sync runs
			err := runProfessionsSync(db, blizzard.srv)

			// then I expect the manual value untouched
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if diff := cmp.Diff(storedSpecialization{ptr(tt.manual), ptr("manual")}, specializationOf(t, db, terrorskullBlacksmithing)); diff != "" {
				t.Errorf("unexpected stored specialization (-want +got):\n%s", diff)
			}
		})
	}
}
