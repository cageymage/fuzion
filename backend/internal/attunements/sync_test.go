package attunements_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/attunements"
	"github.com/cageymage/fuzion/backend/internal/blizzard"
	"github.com/cageymage/fuzion/backend/internal/clock"
	"github.com/cageymage/fuzion/backend/internal/synclog"
	"github.com/cageymage/fuzion/backend/internal/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(testutil.Run(m))
}

var hordeOnyxiaChain = []int{4903, 4941, 4974, 6566, 6567, 6568, 6569, 6570, 6582, 6583, 6584, 6585, 6601, 6602}

var syncedAt = time.Date(2026, 12, 23, 15, 45, 0, 0, time.UTC)

// fakeQuests is one character's completed-quests answer: the ids, or an error status.
type fakeQuests struct {
	status int
	ids    []int
}

// newFakeBlizzardQuests serves /profile/wow/character/{slug}/quests/completed for the slugs
// it was given, answers 404 for every other character, and counts the calls per slug.
func newFakeBlizzardQuests(t *testing.T, bySlug map[string]fakeQuests) (*httptest.Server, map[string]int) {
	t.Helper()

	asked := map[string]int{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"access_token": "app-token"})
	})
	mux.HandleFunc("GET /profile/wow/character/{slug}/quests/completed", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		asked[slug]++
		answer, ok := bySlug[slug]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if answer.status != 0 && answer.status != http.StatusOK {
			http.Error(w, "blizzard says no", answer.status)
			return
		}
		quests := []map[string]any{}
		for _, id := range answer.ids {
			quests = append(quests, map[string]any{"id": id, "name": "Quest"})
		}
		json.NewEncoder(w).Encode(map[string]any{"quests": quests})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, asked
}

func runAttunementsSync(db *sqlx.DB, srv *httptest.Server) error {
	client := blizzard.NewClient(blizzard.Config{
		ClientID: "id", ClientSecret: "secret", BaseURL: srv.URL, AuthURL: srv.URL, Namespace: "profile-forever-us",
	}, nil)
	return attunements.NewSyncBlizzardAttunements(attunements.NewRepo(db), client, synclog.NewRepo(db), clock.Fixed(syncedAt)).Run(context.Background())
}

type storedAttunement struct {
	Name           string     `db:"name"`
	Attunement     string     `db:"attunement"`
	CompletedSteps int        `db:"completed_steps"`
	TotalSteps     int        `db:"total_steps"`
	AttunedAt      *time.Time `db:"attuned_at"`
}

func storedAttunements(t *testing.T, db *sqlx.DB) []storedAttunement {
	t.Helper()
	var rows []storedAttunement
	err := db.Select(&rows, `
		SELECT c.name, a.attunement, a.completed_steps, a.total_steps, a.attuned_at
		FROM character_attunements a JOIN characters c ON c.id = a.character_id
		ORDER BY c.name, a.attunement`)
	if err != nil {
		t.Fatalf("select character_attunements: %v", err)
	}
	// pgx hands back timestamptz in the process-local zone.
	for i := range rows {
		if rows[i].AttunedAt != nil {
			rows[i].AttunedAt = new(rows[i].AttunedAt.UTC())
		}
	}
	return rows
}

type syncLogEntry struct {
	Source  string `db:"source"`
	Status  string `db:"status"`
	Message string `db:"message"`
}

func syncLogEntries(t *testing.T, db *sqlx.DB) []syncLogEntry {
	t.Helper()
	var rows []syncLogEntry
	if err := db.Select(&rows, `SELECT source, status, message FROM sync_log ORDER BY id`); err != nil {
		t.Fatalf("select sync_log: %v", err)
	}
	return rows
}

const (
	tuskiID = "11111111-1111-1111-1111-111111111111"
	kirkID  = "22222222-2222-2222-2222-222222222222"
)

func insertCharacter(t *testing.T, db *sqlx.DB, id, name, surname string, level *int) {
	t.Helper()
	db.MustExec(`
		INSERT INTO characters (id, name, secondary_name, realm, class, role, level)
		VALUES ($1, $2, $3, 'Emberreach', 'Warrior', 'dps', $4)`, id, name, surname, level)
}

func TestSyncBlizzardAttunements_StoresOnyxiaAsAttuned_WhenTheCharacterCompletedTheHordeChain(t *testing.T) {
	// given a level 60 character who completed every quest of the Horde Onyxia chain
	db := testutil.DB(t)
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{"tuski-duskmourne": {ids: hordeOnyxiaChain}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect Onyxia stored as attuned at the sync time
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []storedAttunement{{Name: "Tuski", Attunement: "onyxia", CompletedSteps: 14, TotalSteps: 14, AttunedAt: &syncedAt}}
	if diff := cmp.Diff(want, storedAttunements(t, db)); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_StoresOnyxiaAsAttuned_WhenTheCharacterCompletedOnlyTheAllianceFinalQuest(t *testing.T) {
	// given a character whose completed quests list only Drakefire Amulet, the Alliance attunement quest
	db := testutil.DB(t)
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{"tuski-duskmourne": {ids: []int{6502}}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect Onyxia stored as attuned with the Alliance chain's full step count
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []storedAttunement{{Name: "Tuski", Attunement: "onyxia", CompletedSteps: 16, TotalSteps: 16, AttunedAt: &syncedAt}}
	if diff := cmp.Diff(want, storedAttunements(t, db)); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_StoresProgressWithoutAttuning_WhenTheCharacterIsPartwayThroughTheChain(t *testing.T) {
	// given a character who stopped before the last three quests of the Horde chain
	db := testutil.DB(t)
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{"kirk-fel": {ids: append([]int{1, 2, 3}, hordeOnyxiaChain[:11]...)}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect 11 of 14 steps and no attunement
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []storedAttunement{{Name: "Kirk", Attunement: "onyxia", CompletedSteps: 11, TotalSteps: 14}}
	if diff := cmp.Diff(want, storedAttunements(t, db)); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_CountsEveryCompletedStep_WhenTheTestOfSkullsQuestsWereDoneOutOfOrder(t *testing.T) {
	// given a character who did Axtroz, the last Test of Skulls, before Scryer
	db := testutil.DB(t)
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{"kirk-fel": {ids: append(append([]int{}, hordeOnyxiaChain[:8]...), 6585)}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect all 9 completed quests counted
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []storedAttunement{{Name: "Kirk", Attunement: "onyxia", CompletedSteps: 9, TotalSteps: 14}}
	if diff := cmp.Diff(want, storedAttunements(t, db)); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_StoresNothing_WhenTheCharacterHasNoChainQuests(t *testing.T) {
	// given a character whose completed quests include none of either Onyxia chain
	db := testutil.DB(t)
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{"kirk-fel": {ids: []int{7845, 7846, 7849}}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect no attunement row
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := storedAttunements(t, db); len(got) != 0 {
		t.Errorf("attunements = %+v, want none", got)
	}
}

func TestSyncBlizzardAttunements_DoesNotAskBlizzard_WhenTheCharacterIsAlreadyAttuned(t *testing.T) {
	// given a character already stored as attuned to Onyxia
	db := testutil.DB(t)
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(60))
	db.MustExec(`INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps, attuned_at)
		VALUES ($1, 'onyxia', 14, 14, '2026-12-10T12:00:00Z')`, tuskiID)
	srv, asked := newFakeBlizzardQuests(t, map[string]fakeQuests{"tuski-duskmourne": {ids: hordeOnyxiaChain}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect no quest lookup for them
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if asked["tuski-duskmourne"] != 0 {
		t.Errorf("completed quests asked %d times, want 0", asked["tuski-duskmourne"])
	}
}

func TestSyncBlizzardAttunements_DoesNotAskBlizzard_WhenTheCharacterIsBelowLevel55OrHasNoLevel(t *testing.T) {
	// given a level 54 character and one with no level stored
	db := testutil.DB(t)
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(54))
	insertCharacter(t, db, kirkID, "Kirk", "Fel", nil)
	srv, asked := newFakeBlizzardQuests(t, map[string]fakeQuests{
		"tuski-duskmourne": {ids: hordeOnyxiaChain[:2]},
		"kirk-fel":         {ids: hordeOnyxiaChain[:2]},
	})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect no quest lookups at all
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(asked) != 0 {
		t.Errorf("completed quests asked for %v, want nobody", asked)
	}
}

func TestSyncBlizzardAttunements_KeepsStoredProgress_WhenTheCompletedQuestsLookupFails(t *testing.T) {
	// given a character with stored progress whose quest lookup fails, and one whose lookup works
	db := testutil.DB(t)
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(60))
	db.MustExec(`INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps)
		VALUES ($1, 'onyxia', 11, 14)`, kirkID)
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{
		"kirk-fel":         {status: http.StatusInternalServerError},
		"tuski-duskmourne": {ids: hordeOnyxiaChain[:3]},
	})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect the stored progress unchanged
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []storedAttunement{
		{Name: "Kirk", Attunement: "onyxia", CompletedSteps: 11, TotalSteps: 14},
		{Name: "Tuski", Attunement: "onyxia", CompletedSteps: 3, TotalSteps: 14},
	}
	if diff := cmp.Diff(want, storedAttunements(t, db)); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_KeepsStoredProgress_WhenBlizzardListsFewerChainQuestsThanStored(t *testing.T) {
	// given a character stored at 11 steps whose quest list now shows only 5
	db := testutil.DB(t)
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	db.MustExec(`INSERT INTO character_attunements (character_id, attunement, completed_steps, total_steps)
		VALUES ($1, 'onyxia', 11, 14)`, kirkID)
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{"kirk-fel": {ids: hordeOnyxiaChain[:5]}})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect the stored 11 steps kept
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []storedAttunement{{Name: "Kirk", Attunement: "onyxia", CompletedSteps: 11, TotalSteps: 14}}
	if diff := cmp.Diff(want, storedAttunements(t, db)); diff != "" {
		t.Errorf("unexpected attunements (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_CountsTheFailureInAnOkSyncLog_WhenOneOfSeveralLookupsFails(t *testing.T) {
	// given an attuned character, one Blizzard cannot find, and one whose lookup fails
	db := testutil.DB(t)
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(60))
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	insertCharacter(t, db, "33333333-3333-3333-3333-333333333333", "Gone", "Missing", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{
		"tuski-duskmourne": {ids: hordeOnyxiaChain},
		"kirk-fel":         {status: http.StatusInternalServerError},
	})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect an ok sync log entry counting one attunement, one not found and one failure
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []syncLogEntry{{Source: "blizzard-attunements", Status: "ok", Message: "3 characters: 1 attunements found, 1 not found, 1 quest lookups failed"}}
	if diff := cmp.Diff(want, syncLogEntries(t, db)); diff != "" {
		t.Errorf("unexpected sync log (-want +got):\n%s", diff)
	}
}

func TestSyncBlizzardAttunements_RecordsAnError_WhenEveryLookupFails(t *testing.T) {
	// given two characters whose quest lookups both fail
	db := testutil.DB(t)
	insertCharacter(t, db, tuskiID, "Tuski", "Duskmourne", new(60))
	insertCharacter(t, db, kirkID, "Kirk", "Fel", new(60))
	srv, _ := newFakeBlizzardQuests(t, map[string]fakeQuests{
		"tuski-duskmourne": {status: http.StatusInternalServerError},
		"kirk-fel":         {status: http.StatusInternalServerError},
	})

	// when the attunements sync runs
	err := runAttunementsSync(db, srv)

	// then I expect the run to fail and an error sync log entry
	if err == nil {
		t.Fatal("sync = nil, want an error")
	}
	entries := syncLogEntries(t, db)
	if len(entries) != 1 || entries[0].Status != "error" || !strings.HasPrefix(entries[0].Message, "all 2 quest lookups failed") {
		t.Errorf("sync log = %+v, want one error entry starting %q", entries, "all 2 quest lookups failed")
	}
}
