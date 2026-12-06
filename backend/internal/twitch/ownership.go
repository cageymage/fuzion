package twitch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Ownership proves who owns a Twitch account: the member signs in on Twitch and the
// account behind the sign-in is returned. It asks for no scopes and keeps no token,
// because only the account ID is needed.
type Ownership struct {
	client      *Client
	redirectURL string
}

func NewOwnership(cfg Config, redirectURL string, httpClient *http.Client) *Ownership {
	return &Ownership{client: NewClient(cfg, httpClient), redirectURL: redirectURL}
}

func (o *Ownership) AuthURL(state string) string {
	q := url.Values{}
	q.Set("client_id", o.client.cfg.ClientID)
	q.Set("redirect_uri", o.redirectURL)
	q.Set("response_type", "code")
	q.Set("state", state)
	return o.client.cfg.AuthURL + "/oauth2/authorize?" + q.Encode()
}

func (o *Ownership) Exchange(ctx context.Context, code string) (User, error) {
	token, err := o.exchangeCode(ctx, code)
	if err != nil {
		return User{}, fmt.Errorf("exchange twitch code: %w", err)
	}
	user, err := o.signedInUser(ctx, token)
	if err != nil {
		return User{}, fmt.Errorf("fetch signed-in twitch user: %w", err)
	}
	return user, nil
}

func (o *Ownership) exchangeCode(ctx context.Context, code string) (string, error) {
	cfg := o.client.cfg
	form := url.Values{}
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", o.redirectURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.AuthURL+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := o.client.do(req, &body); err != nil {
		return "", err
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("token response has no access_token")
	}
	return body.AccessToken, nil
}

// Helix Get Users without a login or id parameter returns the account the token belongs to.
func (o *Ownership) signedInUser(ctx context.Context, token string) (User, error) {
	cfg := o.client.cfg
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.BaseURL+"/helix/users", nil)
	if err != nil {
		return User{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Client-Id", cfg.ClientID)

	var body struct {
		Data []struct {
			ID    string `json:"id"`
			Login string `json:"login"`
		} `json:"data"`
	}
	if err := o.client.do(req, &body); err != nil {
		return User{}, err
	}
	if len(body.Data) != 1 || body.Data[0].ID == "" {
		return User{}, fmt.Errorf("users response has no signed-in account")
	}
	return User{ID: body.Data[0].ID, Login: strings.ToLower(body.Data[0].Login)}, nil
}
