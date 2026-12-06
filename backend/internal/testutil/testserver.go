package testutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/applications"
	"github.com/cageymage/fuzion/backend/internal/auth"
	"github.com/cageymage/fuzion/backend/internal/clock"
	"github.com/cageymage/fuzion/backend/internal/discord"
	"github.com/cageymage/fuzion/backend/internal/images"
	"github.com/cageymage/fuzion/backend/internal/news"
	"github.com/cageymage/fuzion/backend/internal/professions"
	"github.com/cageymage/fuzion/backend/internal/raidhelper"
	"github.com/cageymage/fuzion/backend/internal/raidprogress"
	"github.com/cageymage/fuzion/backend/internal/raids"
	"github.com/cageymage/fuzion/backend/internal/rankrequests"
	"github.com/cageymage/fuzion/backend/internal/roster"
	"github.com/cageymage/fuzion/backend/internal/server"
	"github.com/cageymage/fuzion/backend/internal/streams"
	"github.com/cageymage/fuzion/backend/internal/submissions"
	"github.com/cageymage/fuzion/backend/internal/surveys"
	"github.com/cageymage/fuzion/backend/internal/turnstile"
	"github.com/cageymage/fuzion/backend/internal/twitch"
	"github.com/cageymage/fuzion/backend/internal/youtube"
)

// FixedNow is the instant every server built by NewServer reports as "now".
var FixedNow = time.Date(2026, 3, 14, 20, 0, 0, 0, time.UTC)

// SiteBaseURL is the public site address that Discord announcements and notifications link to.
const SiteBaseURL = "https://fuzion.example"

// RaidHelperWebhookKey is the fake webhook key from plans/integrations/raid-helper-samples:
// 30 mixed-case alphanumerics, the same shape as a real one.
const RaidHelperWebhookKey = "aB3dE5gH7jK9mN1pQ3sT5vW7yZ9bC1"

type Server struct {
	*httptest.Server
	Discord   *FakeDiscord
	BattleNet *FakeBattleNet
	Webhook   *FakeWebhook
	// Announcements is the news announcements channel, separate from Webhook (recruiting).
	Announcements *FakeWebhook
	// RankRequests is the officers' rank requests channel.
	RankRequests *FakeWebhook
	YouTube       *FakeYouTube
	Turnstile     *FakeTurnstile
	Twitch        *FakeTwitch
	// Shell is the static site's index.html that per-post news pages wrap tags around.
	Shell *FakeShell

	db     *sqlx.DB
	client *http.Client
}

type ServerOption func(*serverOptions)

type serverOptions struct {
	youTubePlaylistID    string
	twitchCredentials    bool
	twitchVerification   bool
	recruitingWebhook    bool
	announcementsWebhook bool
	rankRequestsWebhook  bool
	turnstile            bool
	raidHelperWebhookKey string
	discordGuildID       string
	submissionsDisabled  bool
	submissionStorage    int64
	submissionSlots      int
}

// SubmissionStorageLimit is the storage ceiling NewServer gives submissions unless a
// test sets its own with WithSubmissionStorageLimit.
const SubmissionStorageLimit = 512 << 20

// WithSubmissionsDisabled builds the server the way a deploy runs with
// SUBMISSIONS_ENABLED=false: uploads are refused, officer review still works.
func WithSubmissionsDisabled() ServerOption {
	return func(o *serverOptions) { o.submissionsDisabled = true }
}

// WithSubmissionStorageLimit sets the total bytes all submissions may hold.
func WithSubmissionStorageLimit(bytes int64) ServerOption {
	return func(o *serverOptions) { o.submissionStorage = bytes }
}

// WithSubmissionUploadSlots sets how many uploads may run at once.
func WithSubmissionUploadSlots(slots int) ServerOption {
	return func(o *serverOptions) { o.submissionSlots = slots }
}

// WithoutDiscordGuild builds the server the way a deploy without
// DISCORD_GUILD_ID runs: every logged-in user counts as a guild member.
func WithoutDiscordGuild() ServerOption {
	return func(o *serverOptions) { o.discordGuildID = "" }
}

// WithoutRaidHelperWebhook builds the server the way a deploy without
// RAID_HELPER_WEBHOOK_SECRET runs: the webhook endpoint is not registered.
func WithoutRaidHelperWebhook() ServerOption {
	return func(o *serverOptions) { o.raidHelperWebhookKey = "" }
}

// WithoutTurnstile builds the server the way a deploy without
// TURNSTILE_SECRET_KEY runs: applications are accepted without a token.
func WithoutTurnstile() ServerOption {
	return func(o *serverOptions) { o.turnstile = false }
}

// WithoutAnnouncementsWebhook builds the server the way a deploy without
// DISCORD_ANNOUNCEMENTS_WEBHOOK_URL runs: published news is not cross-posted.
func WithoutAnnouncementsWebhook() ServerOption {
	return func(o *serverOptions) { o.announcementsWebhook = false }
}

// WithoutRankRequestsWebhook builds the server the way a deploy without
// DISCORD_RANK_REQUESTS_WEBHOOK_URL runs: officers are not pinged about rank requests.
func WithoutRankRequestsWebhook() ServerOption {
	return func(o *serverOptions) { o.rankRequestsWebhook = false }
}

// WithoutRecruitingWebhook builds the server the way a deploy without
// DISCORD_RECRUITING_WEBHOOK_URL runs: new applications are not announced.
func WithoutRecruitingWebhook() ServerOption {
	return func(o *serverOptions) { o.recruitingWebhook = false }
}

// WithoutYouTubePlaylist builds the server the way a deploy without
// YOUTUBE_PLAYLIST_ID runs: suggested videos are disabled.
func WithoutYouTubePlaylist() ServerOption {
	return func(o *serverOptions) { o.youTubePlaylistID = "" }
}

// WithoutTwitchCredentials builds the server the way a deploy without
// TWITCH_CLIENT_ID and TWITCH_CLIENT_SECRET runs: Twitch channels cannot be saved.
func WithoutTwitchCredentials() ServerOption {
	return func(o *serverOptions) { o.twitchCredentials = false }
}

// WithoutTwitchVerification builds the server the way a deploy without
// TWITCH_REDIRECT_URL runs: Twitch submissions wait for an officer.
func WithoutTwitchVerification() ServerOption {
	return func(o *serverOptions) { o.twitchVerification = false }
}

func NewServer(t *testing.T, db *sqlx.DB, opts ...ServerOption) *Server {
	t.Helper()

	options := serverOptions{youTubePlaylistID: YouTubePlaylistID, twitchCredentials: true, twitchVerification: true, recruitingWebhook: true, announcementsWebhook: true, rankRequestsWebhook: true, turnstile: true, raidHelperWebhookKey: RaidHelperWebhookKey, discordGuildID: DiscordGuildID, submissionStorage: SubmissionStorageLimit, submissionSlots: submissions.DefaultUploadSlots}
	for _, opt := range opts {
		opt(&options)
	}

	webhook := NewFakeWebhook(t)
	var recruiting applications.Notifier
	if options.recruitingWebhook {
		recruiting = discord.NewWebhook(webhook.WebhookURL(), webhook.Client())
	}

	announcementsWebhook := NewFakeWebhook(t)
	var announcements news.Notifier
	if options.announcementsWebhook {
		announcements = discord.NewWebhook(announcementsWebhook.WebhookURL(), announcementsWebhook.Client())
	}

	rankRequestsWebhook := NewFakeWebhook(t)
	var rankRequestsNotifier rankrequests.Notifier
	if options.rankRequestsWebhook {
		rankRequestsNotifier = discord.NewWebhook(rankRequestsWebhook.WebhookURL(), rankRequestsWebhook.Client())
	}

	fakeTurnstile := NewFakeTurnstile(t)
	var verifier applications.Verifier
	if options.turnstile {
		verifier = turnstile.NewClient(turnstile.Config{SecretKey: TurnstileSecretKey, BaseURL: fakeTurnstile.URL}, fakeTurnstile.Client())
	}

	fakeTwitch := NewFakeTwitch(t)
	var twitchUsers streams.TwitchUsers
	if options.twitchCredentials {
		twitchUsers = twitch.NewLookup(fakeTwitch.Config(), fakeTwitch.Client())
	}
	var twitchOwnership streams.TwitchOwnership
	if options.twitchVerification {
		twitchOwnership = twitch.NewOwnership(fakeTwitch.Config(), TwitchRedirectURL, fakeTwitch.Client())
	}

	youTube := NewFakeYouTube(t)
	youTubeClient := youtube.NewClient(youtube.Config{APIKey: YouTubeAPIKey, BaseURL: youTube.URL}, youTube.Client())
	suggestedVideos := streams.NewSuggestedVideos(youTubeClient, options.youTubePlaylistID, clock.Fixed(FixedNow))

	discord := NewFakeDiscord(t)
	provider := auth.NewDiscord(auth.DiscordConfig{
		ClientID:     DiscordClientID,
		ClientSecret: DiscordClientSecret,
		RedirectURL:  DiscordRedirectURL,
		BaseURL:      discord.URL,
		GuildID:      options.discordGuildID,
	}, discord.Client())

	fakeBattleNet := NewFakeBattleNet(t)
	battleNet := auth.NewBattleNet(auth.BattleNetConfig{
		ClientID:       BattleNetClientID,
		ClientSecret:   BattleNetClientSecret,
		RedirectURL:    BattleNetRedirectURL,
		BaseURL:        fakeBattleNet.URL,
		ProfileBaseURL: fakeBattleNet.URL,
		Namespace:      BattleNetNamespace,
	}, fakeBattleNet.Client())

	fakeShell := NewFakeShell(t)
	shell := news.NewShellFetcher(fakeShell.URL+"/index.html", fakeShell.Client(), clock.Fixed(FixedNow))

	router := server.New(server.Deps{
		Applications:   applications.NewHandler(applications.NewService(applications.NewRepo(db), clock.Fixed(FixedNow), recruiting, verifier, SiteBaseURL)),
		Auth:           auth.NewHandler(auth.NewService(provider, auth.NewRepo(db), auth.WithDiscordServerMembership(options.discordGuildID), auth.WithBattleNet(battleNet))),
		Images:         images.NewHandler(images.NewService(images.NewRepo(db))),
		News:           news.NewHandler(news.NewService(news.NewRepo(db), clock.Fixed(FixedNow), announcements, SiteBaseURL), shell),
		Professions:    professions.NewHandler(professions.NewService(professions.NewRepo(db))),
		RaidHelper:     raidhelper.NewHandler(raidhelper.NewService(raidhelper.NewRepo(db)), options.raidHelperWebhookKey),
		RaidProgress:   raidprogress.NewHandler(raidprogress.NewService(raidprogress.NewRepo(db), clock.Fixed(FixedNow))),
		Raids:          raids.NewHandler(raids.NewService(raids.NewRepo(db))),
		RankRequests:   rankrequests.NewHandler(rankrequests.NewService(rankrequests.NewRepo(db), clock.Fixed(FixedNow), rankRequestsNotifier, SiteBaseURL)),
		Roster:         roster.NewHandler(roster.NewService(roster.NewRepo(db))),
		Streams:        streams.NewHandler(streams.NewService(streams.NewRepo(db), clock.Fixed(FixedNow), twitchUsers, youTubeClient, twitchOwnership), suggestedVideos),
		Submissions:    submissions.NewHandler(submissions.NewService(submissions.NewRepo(db), clock.Fixed(FixedNow), !options.submissionsDisabled, options.submissionStorage), options.submissionSlots),
		Surveys:        surveys.NewHandler(surveys.NewService(surveys.NewRepo(db), clock.Fixed(FixedNow))),
		AllowedOrigins: []string{"http://localhost:5173"},
	})

	httpServer := httptest.NewServer(router)
	t.Cleanup(httpServer.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	// The client keeps cookies like a browser tab would, but stops at redirects
	// so tests can assert on the 302 and its Location.
	client := httpServer.Client()
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &Server{Server: httpServer, Discord: discord, BattleNet: fakeBattleNet, Webhook: webhook, Announcements: announcementsWebhook, RankRequests: rankRequestsWebhook, YouTube: youTube, Turnstile: fakeTurnstile, Twitch: fakeTwitch, Shell: fakeShell, db: db, client: client}
}

type LoginOption func(*loginOptions)

type loginOptions struct {
	isOfficer       bool
	isAdmin         bool
	inDiscordServer bool
}

// AsOfficer grants the logged-in user officer access.
func AsOfficer() LoginOption { return func(o *loginOptions) { o.isOfficer = true } }

// AsAdmin grants the logged-in user admin (and therefore officer) access.
func AsAdmin() LoginOption { return func(o *loginOptions) { o.isAdmin = true } }

// InDiscordServer marks the logged-in user as a member of the guild's Discord server.
func InDiscordServer() LoginOption { return func(o *loginOptions) { o.inDiscordServer = true } }

// LoginAs inserts a user and a live session for them straight into the
// database and puts the session cookie in the client's jar, so a test can act
// as a logged-in member, officer, or admin without walking the OAuth dance.
func (s *Server) LoginAs(t *testing.T, discordID, username string, opts ...LoginOption) auth.User {
	t.Helper()

	var options loginOptions
	for _, opt := range opts {
		opt(&options)
	}

	var user auth.User
	err := s.db.Get(&user, `
		INSERT INTO users (id, discord_id, username, is_officer, is_admin, in_discord_server)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, discord_id, username, avatar_url, is_officer, is_admin, in_discord_server, created_at, last_seen_at`,
		uuid.New(), discordID, username, options.isOfficer, options.isAdmin, options.inDiscordServer)
	if err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}

	token := sessionTokenFor(discordID)
	s.db.MustExec(`INSERT INTO sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`,
		token, user.ID, time.Now().Add(time.Hour))
	s.SetCookie(t, &http.Cookie{Name: auth.SessionCookieName, Value: token, Path: "/"})
	return user
}

// SwitchTo makes the client act as a user LoginAs created earlier in the test,
// whose session is still in the database.
func (s *Server) SwitchTo(t *testing.T, user auth.User) {
	t.Helper()
	s.SetCookie(t, &http.Cookie{Name: auth.SessionCookieName, Value: sessionTokenFor(user.DiscordID), Path: "/"})
}

func sessionTokenFor(discordID string) string {
	return "session-for-" + discordID
}

// NewMiddlewareProbeServer wires only the real auth middleware chain behind
// two trivial endpoints gated by RequireOfficer and RequireAdmin, so those
// middlewares can be tested directly against a real session/database without
// depending on a feature route that happens to use them.
func NewMiddlewareProbeServer(t *testing.T, db *sqlx.DB) *Server {
	t.Helper()

	discord := NewFakeDiscord(t)
	provider := auth.NewDiscord(auth.DiscordConfig{
		ClientID:     DiscordClientID,
		ClientSecret: DiscordClientSecret,
		RedirectURL:  DiscordRedirectURL,
		BaseURL:      discord.URL,
		GuildID:      DiscordGuildID,
	}, discord.Client())
	authHandler := auth.NewHandler(auth.NewService(provider, auth.NewRepo(db), auth.WithDiscordServerMembership(DiscordGuildID)))

	r := chi.NewRouter()
	r.Use(authHandler.Middleware)
	r.With(auth.RequireOfficer).Get("/officer-only", probeOK)
	r.With(auth.RequireAdmin).Get("/admin-only", probeOK)

	httpServer := httptest.NewServer(r)
	t.Cleanup(httpServer.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	client := httpServer.Client()
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &Server{Server: httpServer, Discord: discord, db: db, client: client}
}

func probeOK(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func (s *Server) SetCookie(t *testing.T, cookie *http.Cookie) {
	t.Helper()

	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	s.client.Jar.SetCookies(u, []*http.Cookie{cookie})
}

func (s *Server) Cookie(t *testing.T, name string) (*http.Cookie, bool) {
	t.Helper()

	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	for _, c := range s.client.Jar.Cookies(u) {
		if c.Name == name {
			return c, true
		}
	}
	return nil, false
}

type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func (s *Server) Get(t *testing.T, path string) Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, s.URL+path, nil)
	if err != nil {
		t.Fatalf("build GET %s: %v", path, err)
	}
	return s.do(t, req)
}

func (s *Server) Post(t *testing.T, path string, body any) Response {
	t.Helper()

	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode body of POST %s: %v", path, err)
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(http.MethodPost, s.URL+path, payload)
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.do(t, req)
}

// PostFile uploads data as a multipart form file, declaring contentType on the part.
func (s *Server) PostFile(t *testing.T, path, field, filename, contentType string, data []byte) Response {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatalf("create multipart part for POST %s: %v", path, err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write multipart part for POST %s: %v", path, err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart body for POST %s: %v", path, err)
	}

	req, err := http.NewRequest(http.MethodPost, s.URL+path, &body)
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return s.do(t, req)
}

// MultipartPart is one part of a PostMultipart body: a file when Filename is set,
// otherwise a plain field.
type MultipartPart struct {
	Field       string
	Filename    string
	ContentType string
	Data        []byte
}

// PostMultipart sends the parts in order, as a browser's FormData does.
func (s *Server) PostMultipart(t *testing.T, path string, parts ...MultipartPart) Response {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, p := range parts {
		header := textproto.MIMEHeader{}
		if p.Filename != "" {
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, p.Field, p.Filename))
		} else {
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q`, p.Field))
		}
		if p.ContentType != "" {
			header.Set("Content-Type", p.ContentType)
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatalf("create multipart part for POST %s: %v", path, err)
		}
		if _, err := part.Write(p.Data); err != nil {
			t.Fatalf("write multipart part for POST %s: %v", path, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart body for POST %s: %v", path, err)
	}

	req, err := http.NewRequest(http.MethodPost, s.URL+path, &body)
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return s.do(t, req)
}

func (s *Server) PostRaw(t *testing.T, path, body string) Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	return s.do(t, req)
}

// PostRawWithHeaders sends body as-is with the given headers, the way a third-party
// webhook sender would.
func (s *Server) PostRawWithHeaders(t *testing.T, path string, body []byte, headers map[string]string) Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, s.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	return s.do(t, req)
}

func (s *Server) Patch(t *testing.T, path string, body any) Response {
	t.Helper()

	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode body of PATCH %s: %v", path, err)
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(http.MethodPatch, s.URL+path, payload)
	if err != nil {
		t.Fatalf("build PATCH %s: %v", path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.do(t, req)
}

func (s *Server) Put(t *testing.T, path string, body any) Response {
	t.Helper()

	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode body of PUT %s: %v", path, err)
	}
	req, err := http.NewRequest(http.MethodPut, s.URL+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("build PUT %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	return s.do(t, req)
}

func (s *Server) Delete(t *testing.T, path string) Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodDelete, s.URL+path, nil)
	if err != nil {
		t.Fatalf("build DELETE %s: %v", path, err)
	}
	return s.do(t, req)
}

func (s *Server) do(t *testing.T, req *http.Request) Response {
	t.Helper()

	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body of %s %s: %v", req.Method, req.URL.Path, err)
	}

	return Response{StatusCode: resp.StatusCode, Header: resp.Header, Body: body}
}

func (r Response) DecodeJSON(t *testing.T, target any) {
	t.Helper()

	if err := json.Unmarshal(r.Body, target); err != nil {
		t.Fatalf("decode JSON response %q: %v", r.Body, err)
	}
}

func (r Response) RequireStatus(t *testing.T, want int) {
	t.Helper()

	if r.StatusCode != want {
		t.Fatalf("expected status %d, got %d with body %q", want, r.StatusCode, r.Body)
	}
}
