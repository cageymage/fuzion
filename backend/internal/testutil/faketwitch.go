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
	TwitchRedirectURL  = "http://localhost:5173/api/me/streams/twitch-callback"
)

// FakeTwitch stands in for the Twitch app token and Helix users endpoints. It knows
// only the accounts added with AddUser.
type FakeTwitch struct {
	*httptest.Server

	// Status, when non-zero, makes every Helix users request fail with that status.
	Status int

	mu             sync.Mutex
	users          []twitch.User
	codes          map[string]twitch.User
	onCodeExchange func()
}

// OnCodeExchange runs fn while Twitch exchanges a sign-in code, standing in for
// changes made while the member is away on Twitch.
func (f *FakeTwitch) OnCodeExchange(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onCodeExchange = fn
}

func NewFakeTwitch(t *testing.T) *FakeTwitch {
	t.Helper()

	fake := &FakeTwitch{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth2/token", fake.token(t))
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
	if code, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer user-token-for-"); ok {
		user, known := f.codes[code]
		if !known {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{{"id": user.ID, "login": user.Login}}})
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

// GrantCode makes the authorization code a sign-in on Twitch hands back resolve to
// user: /oauth2/token accepts it and Helix users, called with the resulting token,
// answers with that account.
func (f *FakeTwitch) GrantCode(code string, user twitch.User) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.codes == nil {
		f.codes = map[string]twitch.User{}
	}
	f.codes[code] = user
}

func (f *FakeTwitch) token(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse token form: %v", err)
		}
		if r.PostForm.Get("grant_type") != "authorization_code" {
			writeJSON(w, http.StatusOK, map[string]any{"access_token": "app-token"})
			return
		}
		code := r.PostForm.Get("code")
		f.mu.Lock()
		_, known := f.codes[code]
		onCodeExchange := f.onCodeExchange
		f.mu.Unlock()
		if onCodeExchange != nil {
			onCodeExchange()
		}
		if !known || r.PostForm.Get("client_id") != TwitchClientID || r.PostForm.Get("client_secret") != TwitchClientSecret || r.PostForm.Get("redirect_uri") != TwitchRedirectURL {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid authorization code"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"access_token": "user-token-for-" + code, "token_type": "bearer"})
	}
}
