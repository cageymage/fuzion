package streams_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/testutil"
	"github.com/cageymage/fuzion/backend/internal/twitch"
)

type memberStreamJSON struct {
	ID            string  `json:"id"`
	StreamerName  string  `json:"streamerName"`
	Platform      string  `json:"platform"`
	Channel       string  `json:"channel"`
	Handle        *string `json:"handle"`
	ChannelURL    string  `json:"channelUrl"`
	Status        string  `json:"status"`
	OwnerName     *string `json:"ownerName"`
	DeclineReason string  `json:"declineReason"`
}

type submittedStream struct {
	StreamerName  string  `db:"streamer_name"`
	TwitchLogin   *string `db:"twitch_login"`
	TwitchUserID  *string `db:"twitch_user_id"`
	Status        string  `db:"status"`
	DeclineReason string  `db:"decline_reason"`
	OwnerName     *string `db:"owner_name"`
}

func submittedStreams(t *testing.T, db *sqlx.DB) []submittedStream {
	t.Helper()
	var rows []submittedStream
	if err := db.Select(&rows, `
		SELECT s.streamer_name, s.twitch_login, s.twitch_user_id, s.status, s.decline_reason, u.username AS owner_name
		FROM streams s LEFT JOIN users u ON u.id = s.owner_user_id
		ORDER BY s.streamer_name`); err != nil {
		t.Fatalf("select streams: %v", err)
	}
	return rows
}

func twitchSubmission(login, name string) map[string]any {
	return map[string]any{"platform": "twitch", "channel": login, "streamerName": name}
}

func TestSubmitStream_CreatesPendingChannel_WhenGuildMemberSubmitsTwitchLogin(t *testing.T) {
	// given Twitch knows the login and I am a guild member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I submit my channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 201 with a pending channel, stored under my account and hidden from the public list
	resp.RequireStatus(t, 201)
	var got memberStreamJSON
	resp.DecodeJSON(t, &got)
	if got.ID == "" {
		t.Errorf("expected an id, got %q", resp.Body)
	}
	got.ID = ""
	want := memberStreamJSON{StreamerName: "Emberfist", Platform: "twitch", Channel: "emberfist", ChannelURL: "https://twitch.tv/emberfist", Status: "pending", OwnerName: ptr("Ember")}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected response (-want +got):\n%s", diff)
	}
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "pending", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
	if body := string(srv.Get(t, "/api/streams").Body); body != "[]\n" {
		t.Errorf("expected the pending channel to stay off the public list, got %q", body)
	}
}

func TestSubmitStream_ReturnsForbidden_WhenNotInTheGuildServer(t *testing.T) {
	// given a logged-in user who is not in the guild's Discord server
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "outsider-1", "Outsider")

	// when I submit a channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 403 and nothing stored
	resp.RequireStatus(t, 403)
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestSubmitStream_ReturnsUnauthorized_WhenAnonymous(t *testing.T) {
	// given no login
	srv := testutil.NewServer(t, testutil.DB(t))

	// when I submit a channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 401
	resp.RequireStatus(t, 401)
}

func TestSubmitStream_ReturnsUnprocessable_WhenTwitchDoesNotKnowTheLogin(t *testing.T) {
	// given a guild member and a Twitch that knows no one
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I submit a mistyped login
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfsit", "Emberfist"))

	// then I expect a 422 and nothing stored
	resp.RequireStatus(t, 422)
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestSubmitStream_ReturnsConflict_WhenMemberAlreadyHasAChannelOnThatPlatform(t *testing.T) {
	// given I already have a pending Twitch channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.Twitch.AddUser(twitch.User{ID: "1002", Login: "emberfist_alt"})
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist")).RequireStatus(t, 201)

	// when I submit a second Twitch channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist_alt", "Emberfist Alt"))

	// then I expect a 409 and only the first channel stored
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"you already have a channel on that platform"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "pending", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestSubmitStream_ReturnsConflict_WhenAnotherChannelEntryAlreadyListsIt(t *testing.T) {
	// given an officer-managed entry for Emberfist
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I submit the same channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 409
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"that channel is already listed"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestSubmitStream_ReplacesTheDeclinedChannel_WhenMemberResubmits(t *testing.T) {
	// given my Twitch submission was declined with a reason
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.Twitch.AddUser(twitch.User{ID: "1002", Login: "emberfist_main"})
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	created := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))
	created.RequireStatus(t, 201)
	var first memberStreamJSON
	created.DecodeJSON(t, &first)
	db.MustExec(`UPDATE streams SET status = 'declined', decline_reason = 'That is your alt' WHERE id = $1`, first.ID)

	// when I submit my main channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist_main", "Emberfist"))

	// then I expect the same row to be pending again with the new channel and no reason
	resp.RequireStatus(t, 201)
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist_main"), TwitchUserID: ptr("1002"), Status: "pending", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestListMyStreams_ReturnsOnlyMyChannelsWithStatusAndReason_WhenLoggedIn(t *testing.T) {
	// given a declined channel of mine and a channel that belongs to someone else
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	other := srv.LoginAs(t, "member-2", "Other", testutil.InDiscordServer())
	me := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, decline_reason, owner_user_id)
		VALUES
			('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'declined', 'That is your alt', $1),
			('`+moonveilID+`', 'Moonveil', '', 'https://twitch.tv/moonveil', 'moonveil', 'pending', '', $2)`, me.ID, other.ID)

	// when I list my channels
	resp := srv.Get(t, "/api/me/streams")

	// then I expect only mine, with the decline reason
	resp.RequireStatus(t, 200)
	var got []memberStreamJSON
	resp.DecodeJSON(t, &got)
	want := []memberStreamJSON{{
		ID: emberfistID, StreamerName: "Emberfist", Platform: "twitch", Channel: "emberfist", ChannelURL: "https://twitch.tv/emberfist",
		Status: "declined", OwnerName: ptr("Ember"), DeclineReason: "That is your alt",
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected channels (-want +got):\n%s", diff)
	}
}

func TestWithdrawStream_RemovesTheChannel_WhenItIsMineAndPending(t *testing.T) {
	// given a pending channel of mine
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	me := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'pending', $1)`, me.ID)

	// when I withdraw it
	resp := srv.Delete(t, "/api/me/streams/"+emberfistID)

	// then I expect a 204 and no channels left
	resp.RequireStatus(t, 204)
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams, got %+v", rows)
	}
}

func TestWithdrawStream_ReturnsConflict_WhenTheChannelIsApproved(t *testing.T) {
	// given an approved channel of mine
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	me := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'approved', $1)`, me.ID)

	// when I withdraw it
	resp := srv.Delete(t, "/api/me/streams/"+emberfistID)

	// then I expect a 409 and the channel kept
	resp.RequireStatus(t, 409)
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), Status: "approved", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestWithdrawStream_ReturnsForbidden_WhenTheChannelBelongsToSomeoneElse(t *testing.T) {
	// given a pending channel owned by another member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	other := srv.LoginAs(t, "member-2", "Other", testutil.InDiscordServer())
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'pending', $1)`, other.ID)

	// when I withdraw it
	resp := srv.Delete(t, "/api/me/streams/"+emberfistID)

	// then I expect a 403 and the channel kept
	resp.RequireStatus(t, 403)
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), Status: "pending", OwnerName: ptr("Other")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func seedPendingSubmission(t *testing.T, db *sqlx.DB, srv *testutil.Server) {
	t.Helper()
	owner := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'pending', $1)`, owner.ID)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
}

func TestResolveStream_ApprovesTheSubmission_WhenOfficerApproves(t *testing.T) {
	// given a pending submission
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedPendingSubmission(t, db, srv)

	// when I approve it
	resp := srv.Patch(t, "/api/streams/"+emberfistID, map[string]any{"status": "approved"})

	// then I expect a 200 with the approved channel, now on the public list
	resp.RequireStatus(t, 200)
	var got memberStreamJSON
	resp.DecodeJSON(t, &got)
	want := memberStreamJSON{ID: emberfistID, StreamerName: "Emberfist", Platform: "twitch", Channel: "emberfist", ChannelURL: "https://twitch.tv/emberfist", Status: "approved", OwnerName: ptr("Ember")}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected response (-want +got):\n%s", diff)
	}
	var public []streamJSON
	srv.Get(t, "/api/streams").DecodeJSON(t, &public)
	var names []string
	for _, s := range public {
		names = append(names, s.StreamerName)
	}
	if diff := cmp.Diff([]string{"Emberfist"}, names); diff != "" {
		t.Errorf("unexpected public streamers (-want +got):\n%s", diff)
	}
}

func TestResolveStream_DeclinesWithReason_WhenOfficerDeclines(t *testing.T) {
	// given a pending submission
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedPendingSubmission(t, db, srv)

	// when I decline it with a reason
	resp := srv.Patch(t, "/api/streams/"+emberfistID, map[string]any{"status": "declined", "reason": " Please use your main channel "})

	// then I expect the trimmed reason stored and the channel off the public list
	resp.RequireStatus(t, 200)
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), Status: "declined", DeclineReason: "Please use your main channel", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
	if body := string(srv.Get(t, "/api/streams").Body); body != "[]\n" {
		t.Errorf("expected nothing on the public list, got %q", body)
	}
}

func TestResolveStream_ReturnsConflict_WhenTheSubmissionIsNotPending(t *testing.T) {
	// given an already approved channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedPendingSubmission(t, db, srv)
	db.MustExec(`UPDATE streams SET status = 'approved'`)

	// when I decline it
	resp := srv.Patch(t, "/api/streams/"+emberfistID, map[string]any{"status": "declined"})

	// then I expect a 409
	resp.RequireStatus(t, 409)
}

func TestResolveStream_ReturnsBadRequest_WhenInputIsInvalid(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"the status is pending", map[string]any{"status": "pending"}, "status: must be approved or declined"},
		{"the reason is too long", map[string]any{"status": "declined", "reason": strings.Repeat("x", 501)}, "reason: must be at most 500 characters"},
	}
	for _, tc := range cases {
		t.Run("when "+tc.name, func(t *testing.T) {
			// given a pending submission
			db := testutil.DB(t)
			srv := testutil.NewServer(t, db)
			seedPendingSubmission(t, db, srv)

			// when I resolve it with that input
			resp := srv.Patch(t, "/api/streams/"+emberfistID, tc.body)

			// then I expect a 400 naming the problem
			resp.RequireStatus(t, 400)
			if got, want := string(resp.Body), `{"error":"`+tc.want+`"}`+"\n"; got != want {
				t.Errorf("unexpected body %q, want %q", got, want)
			}
		})
	}
}

func TestResolveStream_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a member
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I approve a submission
	resp := srv.Patch(t, "/api/streams/"+emberfistID, map[string]any{"status": "approved"})

	// then I expect a 403
	resp.RequireStatus(t, 403)
}

func TestCountPendingStreams_ReturnsTheNumberOfPendingSubmissions_WhenOfficer(t *testing.T) {
	// given one pending submission and one approved channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedPendingSubmission(t, db, srv)
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status)
		VALUES ('` + moonveilID + `', 'Moonveil', '', 'https://twitch.tv/moonveil', 'moonveil', 'approved')`)

	// when I ask how many are pending
	resp := srv.Get(t, "/api/streams/pending-count")

	// then I expect 1
	resp.RequireStatus(t, 200)
	if got := string(resp.Body); got != `{"pending":1}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}
