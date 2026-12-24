package roster_test

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/cageymage/fuzion/backend/internal/testutil"
)

type attunementJSON struct {
	Attunement     string  `json:"attunement"`
	CompletedSteps int     `json:"completedSteps"`
	TotalSteps     int     `json:"totalSteps"`
	AttunedAt      *string `json:"attunedAt"`
}

type characterAttunementsJSON struct {
	Name        string           `json:"name"`
	Attunements []attunementJSON `json:"attunements"`
}

func TestListRoster_ReturnsEachCharactersAttunements(t *testing.T) {
	// given a character attuned to Onyxia, one partway through its chain, and one who has not started
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	db.MustExec(`
		INSERT INTO characters (id, name, secondary_name, realm, class, role, is_main)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Tuski', 'Duskmourne', 'Emberreach', 'Warrior', 'tank', true),
			('22222222-2222-2222-2222-222222222222', 'Kirk', 'Fel', 'Emberreach', 'Warlock', 'dps', true),
			('33333333-3333-3333-3333-333333333333', 'Newbie', 'Fresh', 'Emberreach', 'Mage', 'dps', true)`)
	db.MustExec(`
		INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps, attuned_at)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'onyxia', 14, 14, '2026-12-10T12:00:00Z'),
			('22222222-2222-2222-2222-222222222222', 'onyxia', 11, 14, NULL)`)

	// when I ask for the roster
	resp := srv.Get(t, "/api/roster")

	// then I expect each character's stored attunements, and an empty list for the one without
	resp.RequireStatus(t, http.StatusOK)
	var got []characterAttunementsJSON
	resp.DecodeJSON(t, &got)
	want := []characterAttunementsJSON{
		{Name: "Kirk", Attunements: []attunementJSON{{Attunement: "onyxia", CompletedSteps: 11, TotalSteps: 14}}},
		{Name: "Newbie", Attunements: []attunementJSON{}},
		{Name: "Tuski", Attunements: []attunementJSON{{Attunement: "onyxia", CompletedSteps: 14, TotalSteps: 14, AttunedAt: strPtr("2026-12-10T12:00:00Z")}}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestListMyCharacters_ReturnsTheCharactersAttunements(t *testing.T) {
	// given my character partway through the Onyxia chain
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	me := srv.LoginAs(t, "80351110224678912", "thundermane")
	insertOwnedCharacter(t, db, tankardID, "Tankard", true, &me.ID)
	db.MustExec(`
		INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps)
		VALUES ($1, 'onyxia', 5, 14)`, tankardID)

	// when I list my characters
	resp := srv.Get(t, "/api/me/characters")

	// then I expect the character's Onyxia progress
	resp.RequireStatus(t, http.StatusOK)
	var got []characterAttunementsJSON
	resp.DecodeJSON(t, &got)
	want := []characterAttunementsJSON{
		{Name: "Tankard", Attunements: []attunementJSON{{Attunement: "onyxia", CompletedSteps: 5, TotalSteps: 14}}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestUpdateCharacter_ReturnsTheCharactersAttunements_WhenAnOfficerEditsIt(t *testing.T) {
	// given an officer and a character attuned to Onyxia
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
	db.MustExec(`
		INSERT INTO characters (id, name, secondary_name, realm, class, role, is_main)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Tuski', 'Duskmourne', 'Emberreach', 'Warrior', 'tank', true)`)
	db.MustExec(`
		INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps, attuned_at)
		VALUES ('11111111-1111-1111-1111-111111111111', 'onyxia', 14, 14, '2026-12-10T12:00:00Z')`)

	// when I change the character's raid team
	resp := srv.Patch(t, "/api/roster/11111111-1111-1111-1111-111111111111", map[string]any{"raidTeam": "Team 1"})

	// then I expect the response to keep the character's attunement
	resp.RequireStatus(t, http.StatusOK)
	var got characterAttunementsJSON
	resp.DecodeJSON(t, &got)
	want := characterAttunementsJSON{
		Name:        "Tuski",
		Attunements: []attunementJSON{{Attunement: "onyxia", CompletedSteps: 14, TotalSteps: 14, AttunedAt: strPtr("2026-12-10T12:00:00Z")}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}
