package streams_test

import (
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

func TestSubmitStream_ReturnsServiceUnavailableWithNotSetUpMessage_WhenTwitchIsNotConfigured(t *testing.T) {
	// given a deploy without Twitch credentials
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db, testutil.WithoutTwitchCredentials())
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I submit my Twitch login
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 503 saying Twitch is not set up, and nothing stored
	resp.RequireStatus(t, 503)
	if got := string(resp.Body); got != `{"error":"twitch is not set up on this site yet, ask an admin"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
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
	if got := string(resp.Body); got != `{"error":"that channel is already listed or waiting for review"}`+"\n" {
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

func TestWithdrawStream_RemovesTheChannel_WhenItIsMineAndDeclined(t *testing.T) {
	// given a declined channel of mine
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	me := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, decline_reason, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'declined', 'That is your alt', $1)`, me.ID)

	// when I withdraw it
	resp := srv.Delete(t, "/api/me/streams/"+emberfistID)

	// then I expect a 204 and no channels left
	resp.RequireStatus(t, 204)
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams, got %+v", rows)
	}
}

func TestSubmitStream_CreatesPendingChannel_WhenTheSameChannelWasDeclinedForAnotherMember(t *testing.T) {
	// given another member's declined submission of the Emberfist channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	other := srv.LoginAs(t, "member-2", "Other", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id, status, decline_reason, owner_user_id)
		VALUES ('`+moonveilID+`', 'Not Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', '1001', 'declined', 'Not your channel', $1)`, other.ID)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I submit my own channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 201 and my pending channel stored next to the declined one
	resp.RequireStatus(t, 201)
	wantStored := []submittedStream{
		{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "pending", OwnerName: ptr("Ember")},
		{StreamerName: "Not Emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "declined", DeclineReason: "Not your channel", OwnerName: ptr("Other")},
	}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestSubmitStream_ClearsTheReviewStamp_WhenMemberResubmitsAfterADecline(t *testing.T) {
	// given my Twitch submission was declined by an officer
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1002", Login: "emberfist_main"})
	officer := srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
	me := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, decline_reason, owner_user_id, reviewed_by, reviewed_at)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'declined', 'That is your alt', $1, $2, now())`, me.ID, officer.ID)

	// when I submit my main channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist_main", "Emberfist"))

	// then I expect the row to be pending with no reviewer or review time
	resp.RequireStatus(t, 201)
	if diff := cmp.Diff(reviewStamp{}, storedReviewStamp(t, db, emberfistID)); diff != "" {
		t.Errorf("unexpected review stamp (-want +got):\n%s", diff)
	}
}
