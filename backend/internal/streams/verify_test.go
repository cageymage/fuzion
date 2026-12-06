package streams_test

import (
	"net/url"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/testutil"
	"github.com/cageymage/fuzion/backend/internal/twitch"
)

type verifiableStreamJSON struct {
	ID        string `json:"id"`
	CanVerify bool   `json:"canVerify"`
}

func submitEmberfist(t *testing.T, srv *testutil.Server) string {
	t.Helper()
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))
	resp.RequireStatus(t, 201)
	var created memberStreamJSON
	resp.DecodeJSON(t, &created)
	return created.ID
}

func startVerification(t *testing.T, srv *testutil.Server, streamID string) string {
	t.Helper()
	resp := srv.Get(t, "/api/me/streams/"+streamID+"/twitch-verify")
	resp.RequireStatus(t, 302)
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse verify redirect: %v", err)
	}
	return location.Query().Get("state")
}

func storedStatuses(t *testing.T, db *sqlx.DB) []string {
	t.Helper()
	var statuses []string
	if err := db.Select(&statuses, `SELECT status FROM streams ORDER BY streamer_name`); err != nil {
		t.Fatalf("select statuses: %v", err)
	}
	return statuses
}

func TestListMyStreams_OffersVerification_WhenTheChannelIsAPendingTwitchChannel(t *testing.T) {
	// given a pending Twitch submission
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)

	// when I list my channels
	resp := srv.Get(t, "/api/me/streams")

	// then I expect it to be offered for verification
	resp.RequireStatus(t, 200)
	var got []verifiableStreamJSON
	resp.DecodeJSON(t, &got)
	if diff := cmp.Diff([]verifiableStreamJSON{{ID: id, CanVerify: true}}, got); diff != "" {
		t.Errorf("unexpected channels (-want +got):\n%s", diff)
	}
}

func TestListMyStreams_DoesNotOfferVerification_WhenTheChannelIsOnYouTube(t *testing.T) {
	// given a pending YouTube submission
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	owner := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	var id string
	if err := db.Get(&id, `INSERT INTO streams (streamer_name, game_name, channel_url, youtube_channel_id, youtube_handle, status, owner_user_id)
		VALUES ('Ember', '', 'https://youtube.com/@ember', 'UC1234567890123456789012', '@ember', 'pending', $1) RETURNING id`, owner.ID); err != nil {
		t.Fatalf("insert stream: %v", err)
	}

	// when I list my channels
	resp := srv.Get(t, "/api/me/streams")

	// then I expect it not to be offered for verification
	resp.RequireStatus(t, 200)
	var got []verifiableStreamJSON
	resp.DecodeJSON(t, &got)
	if diff := cmp.Diff([]verifiableStreamJSON{{ID: id, CanVerify: false}}, got); diff != "" {
		t.Errorf("unexpected channels (-want +got):\n%s", diff)
	}
}

func TestListMyStreams_DoesNotOfferVerification_WhenTheChannelIsAlreadyApproved(t *testing.T) {
	// given a Twitch submission an officer already approved
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	db.MustExec(`UPDATE streams SET status = 'approved'`)

	// when I list my channels
	resp := srv.Get(t, "/api/me/streams")

	// then I expect it not to be offered for verification
	resp.RequireStatus(t, 200)
	var got []verifiableStreamJSON
	resp.DecodeJSON(t, &got)
	if diff := cmp.Diff([]verifiableStreamJSON{{ID: id, CanVerify: false}}, got); diff != "" {
		t.Errorf("unexpected channels (-want +got):\n%s", diff)
	}
}

func TestListMyStreams_DoesNotOfferVerification_WhenVerificationIsNotConfigured(t *testing.T) {
	// given a pending Twitch submission on a deploy without TWITCH_REDIRECT_URL
	srv := testutil.NewServer(t, testutil.DB(t), testutil.WithoutTwitchVerification())
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)

	// when I list my channels
	resp := srv.Get(t, "/api/me/streams")

	// then I expect it not to be offered for verification
	resp.RequireStatus(t, 200)
	var got []verifiableStreamJSON
	resp.DecodeJSON(t, &got)
	if diff := cmp.Diff([]verifiableStreamJSON{{ID: id, CanVerify: false}}, got); diff != "" {
		t.Errorf("unexpected channels (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitch_ReturnsNotFound_WhenVerificationIsNotConfigured(t *testing.T) {
	// given a pending Twitch submission on a deploy without TWITCH_REDIRECT_URL
	srv := testutil.NewServer(t, testutil.DB(t), testutil.WithoutTwitchVerification())
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)

	// when I start verifying it
	resp := srv.Get(t, "/api/me/streams/"+id+"/twitch-verify")

	// then I expect a 404
	resp.RequireStatus(t, 404)
}

func TestVerifyTwitch_RedirectsToTwitchWithoutScopes_WhenMemberStartsVerification(t *testing.T) {
	// given a pending Twitch submission
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)

	// when I start verifying it
	resp := srv.Get(t, "/api/me/streams/"+id+"/twitch-verify")

	// then I expect a redirect to Twitch's authorize URL with no scope and a state matching the cookie
	resp.RequireStatus(t, 302)
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect location: %v", err)
	}
	if got := location.Scheme + "://" + location.Host + location.Path; got != srv.Twitch.URL+"/oauth2/authorize" {
		t.Errorf("expected redirect to the fake Twitch authorize endpoint, got %s", got)
	}
	query := location.Query()
	wantQuery := url.Values{"client_id": {testutil.TwitchClientID}, "redirect_uri": {testutil.TwitchRedirectURL}, "response_type": {"code"}, "state": {query.Get("state")}}
	if diff := cmp.Diff(wantQuery, query); diff != "" {
		t.Errorf("unexpected authorize query (-want +got):\n%s", diff)
	}
	if cookie, ok := srv.Cookie(t, "fuzion_oauth_state"); !ok || cookie.Value != query.Get("state") {
		t.Errorf("state cookie does not match redirect state %q", query.Get("state"))
	}
}

func TestVerifyTwitch_ReturnsForbidden_WhenTheChannelBelongsToAnotherMember(t *testing.T) {
	// given a pending submission by another member
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	srv.LoginAs(t, "member-2", "Other", testutil.InDiscordServer())

	// when I start verifying it
	resp := srv.Get(t, "/api/me/streams/"+id+"/twitch-verify")

	// then I expect a 403
	resp.RequireStatus(t, 403)
}

func TestVerifyTwitch_ReturnsConflict_WhenTheChannelIsOnYouTube(t *testing.T) {
	// given a pending YouTube submission
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	owner := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	var id string
	if err := db.Get(&id, `INSERT INTO streams (streamer_name, game_name, channel_url, youtube_channel_id, youtube_handle, status, owner_user_id)
		VALUES ('Ember', '', 'https://youtube.com/@ember', 'UC1234567890123456789012', '@ember', 'pending', $1) RETURNING id`, owner.ID); err != nil {
		t.Fatalf("insert stream: %v", err)
	}

	// when I start verifying it with Twitch
	resp := srv.Get(t, "/api/me/streams/"+id+"/twitch-verify")

	// then I expect a 409
	resp.RequireStatus(t, 409)
}

func TestVerifyTwitchCallback_ApprovesTheChannel_WhenTheSignedInAccountOwnsIt(t *testing.T) {
	// given a pending submission and a Twitch sign-in as the same account
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})

	// when Twitch sends me back with a code
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state="+url.QueryEscape(state))

	// then I expect to land on the dashboard with the channel approved
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard?twitch=verified" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"approved"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_RecordsTheTimeWithNoOfficer_WhenItApprovesTheChannel(t *testing.T) {
	// given a pending submission and a Twitch sign-in as the same account
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})

	// when Twitch sends me back with a code
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state="+url.QueryEscape(state))

	// then I expect the approval stamped with the current time and no reviewer
	resp.RequireStatus(t, 302)
	want := reviewStamp{ReviewedBy: nil, ReviewedAt: &testutil.FixedNow}
	if diff := cmp.Diff(want, storedReviewStamp(t, db, id)); diff != "" {
		t.Errorf("unexpected review stamp (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_LeavesTheChannelPending_WhenAnOfficerChangesTheChannelDuringSignIn(t *testing.T) {
	// given a pending submission an officer points at another Twitch channel while I am signing in
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})
	srv.Twitch.OnCodeExchange(func() {
		db.MustExec(`UPDATE streams SET twitch_user_id = '2002', twitch_login = 'someoneelse'`)
	})

	// when Twitch sends me back with the account the channel was submitted with
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state="+url.QueryEscape(state))

	// then I expect a mismatch message and the channel still pending
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard?twitch=mismatch" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_LeavesTheChannelPending_WhenTheSignedInAccountIsAnotherChannel(t *testing.T) {
	// given a pending submission and a Twitch sign-in as a different account
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-2", twitch.User{ID: "2002", Login: "someoneelse"})

	// when Twitch sends me back with a code
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-2&state="+url.QueryEscape(state))

	// then I expect a mismatch message and the channel still pending
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard?twitch=mismatch" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_LeavesTheChannelPending_WhenTheMemberCancelsOnTwitch(t *testing.T) {
	// given a verification the member cancels on Twitch's consent screen
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)

	// when Twitch sends me back with an error
	resp := srv.Get(t, "/api/me/streams/twitch-callback?error=access_denied&state="+url.QueryEscape(state))

	// then I expect to land on the dashboard with the channel still pending
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_ReturnsBadRequest_WhenTheStateDiffersFromTheCookie(t *testing.T) {
	// given a started verification
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})

	// when the callback carries another state
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state=forged."+id)

	// then I expect a 400 and the channel still pending
	resp.RequireStatus(t, 400)
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_LeavesTheChannelDeclined_WhenAnOfficerDeclinedItDuringSignIn(t *testing.T) {
	// given a submission an officer declined while I was on Twitch
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})
	db.MustExec(`UPDATE streams SET status = 'declined'`)

	// when Twitch sends me back with the matching account
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state="+url.QueryEscape(state))

	// then I expect the channel to stay declined
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard?twitch=not-pending" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"declined"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_LeavesTheChannelPending_WhenTheMemberIsBlockedButStillPending(t *testing.T) {
	// given a member blocked without their pending row being declined
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	member := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})
	db.MustExec(`INSERT INTO stream_blocks (user_id) VALUES ($1)`, member.ID)

	// when Twitch sends me back with the matching account
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state="+url.QueryEscape(state))

	// then I expect a blocked message and the channel still pending
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard?twitch=blocked" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_LeavesTheChannelPending_WhenTheChannelIsBlocked(t *testing.T) {
	// given a pending submission whose channel is blocked, though I am not
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)
	srv.Twitch.GrantCode("code-1", twitch.User{ID: "1001", Login: "emberfist"})
	db.MustExec(`INSERT INTO stream_blocks (platform, channel_key) VALUES ('twitch', '1001')`)

	// when Twitch sends me back with the matching account
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=code-1&state="+url.QueryEscape(state))

	// then I expect a channel-blocked message and the channel still pending
	resp.RequireStatus(t, 302)
	if got := resp.Header.Get("Location"); got != "/dashboard?twitch=channel-blocked" {
		t.Errorf("unexpected redirect %q", got)
	}
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}

func TestVerifyTwitchCallback_ReturnsBadGateway_WhenTwitchRejectsTheCode(t *testing.T) {
	// given a started verification and a code Twitch does not know
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	id := submitEmberfist(t, srv)
	state := startVerification(t, srv, id)

	// when Twitch sends me back with that code
	resp := srv.Get(t, "/api/me/streams/twitch-callback?code=unknown&state="+url.QueryEscape(state))

	// then I expect a 502 and the channel still pending
	resp.RequireStatus(t, 502)
	if diff := cmp.Diff([]string{"pending"}, storedStatuses(t, db)); diff != "" {
		t.Errorf("unexpected statuses (-want +got):\n%s", diff)
	}
}
