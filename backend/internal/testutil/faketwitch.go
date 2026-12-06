package testutil

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cageymage/fuzion/backend/internal/twitch"
)

const (
	TwitchClientID     = "test-twitch-id"
	TwitchClientSecret = "test-twitch-secret"
)

// FakeTwitch stands in for the Twitch app token and Helix users endpoints. It knows
// only the accounts added with AddUser.
type FakeTwitch struct {
	*httptest.Server

	// Status, when non-zero, makes every Helix users request fail with that status.
	Status int

	mu    sync.Mutex
	users []twitch.User
}

func NewFakeTwitch(t *testing.T) *FakeTwitch {
	t.Helper()

	fake := &FakeTwitch{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"access_token": "app-token"})
	})
	mux.HandleFunc("GET /helix/users", fake.usersList)
	fake.Server = httptest.NewServer(mux)
	t.Cleanup(fake.Close)
	return fake
}

func (f *FakeTwitch) Config() twitch.Config {
	return twitch.Config{ClientID: TwitchClientID, ClientSecret: TwitchClientSecret, BaseURL: f.URL, AuthURL: f.URL}
}

func (f *FakeTwitch) AddUser(user twitch.User) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users = append(f.users, user)
}

func (f *FakeTwitch) usersList(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.Status != 0 {
		http.Error(w, "twitch is down", f.Status)
		return
	}
	q := r.URL.Query()
	data := []map[string]any{}
	for _, u := range f.users {
		if contains(q["login"], u.Login) || contains(q["id"], u.ID) {
			data = append(data, map[string]any{"id": u.ID, "login": u.Login, "profile_image_url": u.ProfileImageURL})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}
