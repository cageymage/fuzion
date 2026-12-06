package auth

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"
)

// StartOAuthState sets the state cookie for an OAuth round trip and returns the state
// to send to the provider. The detail rides inside the state, so it comes back with
// the callback and is only trusted once the state matches the cookie.
func StartOAuthState(w http.ResponseWriter, r *http.Request, detail string) (string, error) {
	nonce, err := newState()
	if err != nil {
		return "", fmt.Errorf("generate oauth state: %w", err)
	}
	state := nonce + "." + detail
	http.SetCookie(w, stateCookie(r, state))
	return state, nil
}

// FinishOAuthState clears the state cookie and returns the detail passed to
// StartOAuthState, or false when the callback's state does not match the cookie.
func FinishOAuthState(w http.ResponseWriter, r *http.Request) (string, bool) {
	http.SetCookie(w, expiredCookie(r, stateCookieName))

	cookie, err := r.Cookie(stateCookieName)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.URL.Query().Get("state"))) != 1 {
		return "", false
	}
	_, detail, found := strings.Cut(cookie.Value, ".")
	return detail, found
}
