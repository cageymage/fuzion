package blizzard_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/cageymage/fuzion/backend/internal/blizzard"
)

func newFakeCompletedQuests(t *testing.T, status int) (*httptest.Server, *string) {
	t.Helper()

	body, err := os.ReadFile("testdata/quests_completed.json")
	if err != nil {
		t.Fatalf("read completed quests fixture: %v", err)
	}
	var gotPath string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"access_token":"app-token"}`))
	})
	mux.HandleFunc("GET /profile/wow/character/{slug}/quests/completed", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath() + "?" + r.URL.RawQuery
		if status != http.StatusOK {
			http.Error(w, "blizzard says no", status)
			return
		}
		w.Write(body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &gotPath
}

func TestCompletedQuests_ReturnsEveryQuestID_WhenBlizzardResponds(t *testing.T) {
	// given a Blizzard that lists Tenhams' completed quests
	srv, _ := newFakeCompletedQuests(t, http.StatusOK)
	client := professionsClient(srv)

	// when I ask for the completed quests
	got, err := client.CompletedQuests(context.Background(), "tenhams-snrub")

	// then I expect every quest id in the order Blizzard lists them
	if err != nil {
		t.Fatalf("CompletedQuests: %v", err)
	}
	if diff := cmp.Diff([]int{2965, 736, 82665, 5302}, got); diff != "" {
		t.Errorf("unexpected quest ids (-want +got):\n%s", diff)
	}
}

func TestCompletedQuests_RequestsTheCharacterSlugInTheConfiguredNamespace(t *testing.T) {
	// given a Blizzard that records the request path
	srv, gotPath := newFakeCompletedQuests(t, http.StatusOK)
	client := professionsClient(srv)

	// when I ask for the completed quests of a character whose slug has a non-ASCII letter
	if _, err := client.CompletedQuests(context.Background(), "swamplörd-atrocitus"); err != nil {
		t.Fatalf("CompletedQuests: %v", err)
	}

	// then I expect the slug escaped in the path and the namespace and locale in the query
	want := "/profile/wow/character/swampl%C3%B6rd-atrocitus/quests/completed?locale=en_US&namespace=profile-forever-us"
	if *gotPath != want {
		t.Errorf("request = %q, want %q", *gotPath, want)
	}
}

func TestCompletedQuests_ReturnsErrNotFound_WhenBlizzardRespondsWithNotFound(t *testing.T) {
	// given a Blizzard that does not know the character
	srv, _ := newFakeCompletedQuests(t, http.StatusNotFound)
	client := professionsClient(srv)

	// when I ask for the character's completed quests
	_, err := client.CompletedQuests(context.Background(), "nobody-here")

	// then I expect an error that is blizzard.ErrNotFound
	if !errors.Is(err, blizzard.ErrNotFound) {
		t.Errorf("err = %v, want blizzard.ErrNotFound", err)
	}
}

func TestCompletedQuests_ReturnsPlainError_WhenBlizzardFails(t *testing.T) {
	// given a Blizzard that answers with a server error
	srv, _ := newFakeCompletedQuests(t, http.StatusInternalServerError)
	client := professionsClient(srv)

	// when I ask for a character's completed quests
	_, err := client.CompletedQuests(context.Background(), "tenhams-snrub")

	// then I expect an error that is not ErrNotFound, so a caller does not treat it as a missing character
	if err == nil || errors.Is(err, blizzard.ErrNotFound) {
		t.Errorf("err = %v, want a non-ErrNotFound error", err)
	}
}
