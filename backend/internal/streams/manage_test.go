package streams_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/testutil"
	"github.com/cageymage/fuzion/backend/internal/twitch"
)

const (
	emberfistID   = "11111111-1111-1111-1111-111111111111"
	thundermaneID = "22222222-2222-2222-2222-222222222222"
	moonveilID    = "33333333-3333-3333-3333-333333333333"
	youTubeID     = "UCaaaaaaaaaaaaaaaaaaaaaa"
)

type managedStreamJSON struct {
	ID            string  `json:"id"`
	StreamerName  string  `json:"streamerName"`
	Platform      string  `json:"platform"`
	Channel       string  `json:"channel"`
	ChannelURL    string  `json:"channelUrl"`
	Handle        *string `json:"handle"`
	OwnerName     *string `json:"ownerName"`
	DeclineReason string  `json:"declineReason"`
	Status        string  `json:"status"`
}

type storedStream struct {
	StreamerName    string  `db:"streamer_name"`
	ChannelURL      string  `db:"channel_url"`
	TwitchLogin     *string `db:"twitch_login"`
	TwitchUserID    *string `db:"twitch_user_id"`
	YouTubeID       *string `db:"youtube_channel_id"`
	YouTubeHandle   *string `db:"youtube_handle"`
	ProfileImageURL *string `db:"profile_image_url"`
	Status          string  `db:"status"`
}

func storedStreams(t *testing.T, db *sqlx.DB) []storedStream {
	t.Helper()
	var rows []storedStream
	if err := db.Select(&rows, `SELECT streamer_name, channel_url, twitch_login, twitch_user_id, youtube_channel_id, youtube_handle, profile_image_url, status FROM streams ORDER BY streamer_name`); err != nil {
		t.Fatalf("select streams: %v", err)
	}
	return rows
}

func ptr(s string) *string { return &s }

func seedManagedStreams(db *sqlx.DB) {
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id, status)
		VALUES
			('` + emberfistID + `', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', '1001', 'approved'),
			('` + moonveilID + `', 'Moonveil', '', 'https://twitch.tv/moonveil', 'moonveil', '1003', 'pending')`)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, youtube_channel_id, youtube_handle)
		VALUES ('` + thundermaneID + `', 'Thundermane', '', 'https://www.youtube.com/@Thundermane', '` + youTubeID + `', '@Thundermane')`)
}

func TestListManagedStreams_ReturnsEveryChannelWithItsStatus_WhenOfficer(t *testing.T) {
	// given an approved Twitch channel, a pending Twitch channel and an approved YouTube channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I list the channels as an officer
	resp := srv.Get(t, "/api/streams/manage")

	// then I expect all three, ordered by name, with their platform and status
	resp.RequireStatus(t, 200)
	var got []managedStreamJSON
	resp.DecodeJSON(t, &got)
	want := []managedStreamJSON{
		{ID: emberfistID, StreamerName: "Emberfist", Platform: "twitch", Channel: "emberfist", ChannelURL: "https://twitch.tv/emberfist", Status: "approved"},
		{ID: moonveilID, StreamerName: "Moonveil", Platform: "twitch", Channel: "moonveil", ChannelURL: "https://twitch.tv/moonveil", Status: "pending"},
		{ID: thundermaneID, StreamerName: "Thundermane", Platform: "youtube", Channel: youTubeID, Handle: ptr("@Thundermane"), ChannelURL: "https://www.youtube.com/@Thundermane", Status: "approved"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected managed streams (-want +got):\n%s", diff)
	}
}

func TestListManagedStreams_ReturnsUnauthorized_WhenAnonymous(t *testing.T) {
	// given no login
	srv := testutil.NewServer(t, testutil.DB(t))

	// when I list the managed channels
	resp := srv.Get(t, "/api/streams/manage")

	// then I expect a 401
	resp.RequireStatus(t, 401)
}

func TestListManagedStreams_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a logged-in member who is not an officer
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Member")

	// when I list the managed channels
	resp := srv.Get(t, "/api/streams/manage")

	// then I expect a 403
	resp.RequireStatus(t, 403)
}

func TestListAllStreams_ExcludesChannels_WhenTheyAreNotApproved(t *testing.T) {
	// given an approved live channel and a pending live one
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, is_live)
		VALUES
			('` + emberfistID + `', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'approved', true),
			('` + moonveilID + `', 'Moonveil', '', 'https://twitch.tv/moonveil', 'moonveil', 'pending', true)`)

	// when I list the public streams
	resp := srv.Get(t, "/api/streams")

	// then I expect only the approved channel
	resp.RequireStatus(t, 200)
	var got []streamJSON
	resp.DecodeJSON(t, &got)
	var names []string
	for _, s := range got {
		names = append(names, s.StreamerName)
	}
	if diff := cmp.Diff([]string{"Emberfist"}, names); diff != "" {
		t.Errorf("unexpected streamers (-want +got):\n%s", diff)
	}
}

func TestListLiveStreams_ExcludesChannels_WhenTheyAreNotApproved(t *testing.T) {
	// given an approved live channel and a pending live one
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, is_live)
		VALUES
			('` + emberfistID + `', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'approved', true),
			('` + moonveilID + `', 'Moonveil', '', 'https://twitch.tv/moonveil', 'moonveil', 'pending', true)`)

	// when I list the live streams
	resp := srv.Get(t, "/api/streams/live")

	// then I expect only the approved channel
	resp.RequireStatus(t, 200)
	var got []streamJSON
	resp.DecodeJSON(t, &got)
	var names []string
	for _, s := range got {
		names = append(names, s.StreamerName)
	}
	if diff := cmp.Diff([]string{"Emberfist"}, names); diff != "" {
		t.Errorf("unexpected streamers (-want +got):\n%s", diff)
	}
}

func TestCreateStream_AddsTwitchChannel_WhenTheLoginExists(t *testing.T) {
	// given Twitch knows the login Thundermane
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "141981764", Login: "thundermane", ProfileImageURL: "https://cdn.example/thundermane.png"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add the channel with mixed-case input
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": " Thundermane ", "streamerName": "Thundermane"})

	// then I expect a 201 and a stored, approved channel carrying the Twitch user ID and avatar
	resp.RequireStatus(t, 201)
	var got managedStreamJSON
	resp.DecodeJSON(t, &got)
	if got.ID == "" {
		t.Errorf("expected the created channel to have an id, got %q", resp.Body)
	}
	got.ID = ""
	wantResponse := managedStreamJSON{StreamerName: "Thundermane", Platform: "twitch", Channel: "thundermane", ChannelURL: "https://twitch.tv/thundermane", Status: "approved"}
	if diff := cmp.Diff(wantResponse, got); diff != "" {
		t.Errorf("unexpected response (-want +got):\n%s", diff)
	}
	wantStored := []storedStream{{
		StreamerName: "Thundermane", ChannelURL: "https://twitch.tv/thundermane", TwitchLogin: ptr("thundermane"), TwitchUserID: ptr("141981764"),
		ProfileImageURL: ptr("https://cdn.example/thundermane.png"), Status: "approved",
	}}
	if diff := cmp.Diff(wantStored, storedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestCreateStream_AddsYouTubeChannel_WhenYouTubeKnowsTheChannelId(t *testing.T) {
	// given YouTube knows the channel ID and its handle
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.YouTube.AddChannel(testutil.YouTubeChannel{ID: youTubeID, Handle: "@Thundermane", AvatarURL: "https://yt3.example/thundermane.jpg"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a YouTube channel by its ID
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "youtube", "channel": youTubeID, "streamerName": "Thundermane"})

	// then I expect a 201 and an approved row that links to the handle
	resp.RequireStatus(t, 201)
	wantStored := []storedStream{{
		StreamerName: "Thundermane", ChannelURL: "https://www.youtube.com/@Thundermane", YouTubeID: ptr(youTubeID), YouTubeHandle: ptr("@Thundermane"), ProfileImageURL: ptr("https://yt3.example/thundermane.jpg"), Status: "approved",
	}}
	if diff := cmp.Diff(wantStored, storedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestCreateStream_ReturnsUnprocessable_WhenTwitchDoesNotKnowTheLogin(t *testing.T) {
	// given Twitch knows no one
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a mistyped login
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": "thundermaen", "streamerName": "Thundermane"})

	// then I expect a 422 and nothing stored
	resp.RequireStatus(t, 422)
	if got := string(resp.Body); got != `{"error":"twitch does not know that channel"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := storedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestCreateStream_ReturnsBadGateway_WhenTwitchIsDown(t *testing.T) {
	// given Twitch is failing
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.Status = 500
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a Twitch channel
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": "thundermane", "streamerName": "Thundermane"})

	// then I expect a 502 and nothing stored
	resp.RequireStatus(t, 502)
	if got := string(resp.Body); got != `{"error":"twitch could not be reached, try again"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := storedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestCreateStream_ReturnsServiceUnavailableWithNotSetUpMessage_WhenTwitchIsNotConfigured(t *testing.T) {
	// given a deploy without Twitch credentials
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db, testutil.WithoutTwitchCredentials())
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a Twitch channel
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": "thundermane", "streamerName": "Thundermane"})

	// then I expect a 503 saying Twitch is not set up, and nothing stored
	resp.RequireStatus(t, 503)
	if got := string(resp.Body); got != `{"error":"twitch is not set up on this site yet, ask an admin"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := storedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestCreateStream_ReturnsBadRequest_WhenInputIsInvalid(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"the platform is unknown", map[string]any{"platform": "kick", "channel": "thundermane", "streamerName": "Thundermane"}, "platform: must be twitch or youtube"},
		{"the name is blank", map[string]any{"platform": "twitch", "channel": "thundermane", "streamerName": "  "}, "streamerName: is required"},
		{"the Twitch login has illegal characters", map[string]any{"platform": "twitch", "channel": "thunder mane", "streamerName": "Thundermane"}, "channel: must be a Twitch login of up to 25 letters, digits or underscores"},
		{"the YouTube value is a URL", map[string]any{"platform": "youtube", "channel": "https://youtube.com/@thundermane", "streamerName": "Thundermane"}, "channel: must be a YouTube channel ID starting with UC, or an @handle"},
	}
	for _, tc := range cases {
		t.Run("when "+tc.name, func(t *testing.T) {
			// given an officer
			db := testutil.DB(t)
			srv := testutil.NewServer(t, db)
			srv.Twitch.AddUser(twitch.User{ID: "1", Login: "thundermane"})
			srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

			// when I add a channel with that input
			resp := srv.Post(t, "/api/streams", tc.body)

			// then I expect a 400 naming the problem
			resp.RequireStatus(t, 400)
			if got, want := string(resp.Body), `{"error":"`+tc.want+`"}`+"\n"; got != want {
				t.Errorf("unexpected body %q, want %q", got, want)
			}
		})
	}
}

func TestCreateStream_ReturnsConflict_WhenTheChannelIsAlreadyListed(t *testing.T) {
	// given Emberfist is already listed and Twitch knows the login
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add the same channel again
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": "emberfist", "streamerName": "Emberfist again"})

	// then I expect a 409
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"that channel is already listed or waiting for review"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestCreateStream_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a member
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Member")

	// when I add a channel
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "youtube", "channel": youTubeID, "streamerName": "Thundermane"})

	// then I expect a 403
	resp.RequireStatus(t, 403)
}

func TestUpdateStream_RenamesTheStreamer_WhenTheChannelIsUnchanged(t *testing.T) {
	// given a listed Twitch channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I change only the display name
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist the Bold", "channel": "emberfist"})

	// then I expect a 200 with the new name and the same channel
	resp.RequireStatus(t, 200)
	var got managedStreamJSON
	resp.DecodeJSON(t, &got)
	want := managedStreamJSON{ID: emberfistID, StreamerName: "Emberfist the Bold", Platform: "twitch", Channel: "emberfist", ChannelURL: "https://twitch.tv/emberfist", Status: "approved"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected response (-want +got):\n%s", diff)
	}
}

func TestUpdateStream_ResolvesTheNewTwitchAccount_WhenTheLoginChanges(t *testing.T) {
	// given a listed Twitch channel and a different account Twitch knows
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.Twitch.AddUser(twitch.User{ID: "2002", Login: "emberfist_tv", ProfileImageURL: "https://cdn.example/new.png"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I point the entry at the other login
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist", "channel": "emberfist_tv"})

	// then I expect the stored login, URL, user ID and avatar to follow it
	resp.RequireStatus(t, 200)
	wantStored := []storedStream{
		{StreamerName: "Emberfist", ChannelURL: "https://twitch.tv/emberfist_tv", TwitchLogin: ptr("emberfist_tv"), TwitchUserID: ptr("2002"), ProfileImageURL: ptr("https://cdn.example/new.png"), Status: "approved"},
		{StreamerName: "Moonveil", ChannelURL: "https://twitch.tv/moonveil", TwitchLogin: ptr("moonveil"), TwitchUserID: ptr("1003"), Status: "pending"},
		{StreamerName: "Thundermane", ChannelURL: "https://www.youtube.com/@Thundermane", YouTubeID: ptr(youTubeID), YouTubeHandle: ptr("@Thundermane"), Status: "approved"},
	}
	if diff := cmp.Diff(wantStored, storedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestUpdateStream_ReturnsBadRequest_WhenTheChannelIsInvalid(t *testing.T) {
	// given a listed Twitch channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I point it at a login with illegal characters
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist", "channel": "ember fist"})

	// then I expect a 400 naming the problem
	resp.RequireStatus(t, 400)
	if got := string(resp.Body); got != `{"error":"channel: must be a Twitch login of up to 25 letters, digits or underscores"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestUpdateStream_ReturnsConflict_WhenTheNewChannelIsAlreadyListed(t *testing.T) {
	// given Emberfist and Moonveil are listed and Twitch knows Moonveil
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.Twitch.AddUser(twitch.User{ID: "1003", Login: "moonveil"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I point Emberfist at Moonveil's login
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist", "channel": "moonveil"})

	// then I expect a 409 and Emberfist left as it was
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"that channel is already listed or waiting for review"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	wantStored := []storedStream{
		{StreamerName: "Emberfist", ChannelURL: "https://twitch.tv/emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "approved"},
		{StreamerName: "Moonveil", ChannelURL: "https://twitch.tv/moonveil", TwitchLogin: ptr("moonveil"), TwitchUserID: ptr("1003"), Status: "pending"},
		{StreamerName: "Thundermane", ChannelURL: "https://www.youtube.com/@Thundermane", YouTubeID: ptr(youTubeID), YouTubeHandle: ptr("@Thundermane"), Status: "approved"},
	}
	if diff := cmp.Diff(wantStored, storedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestUpdateStream_ReturnsUnprocessable_WhenTwitchDoesNotKnowTheNewLogin(t *testing.T) {
	// given a listed Twitch channel and a Twitch that knows no other login
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I point it at a mistyped login
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist", "channel": "emberfsit"})

	// then I expect a 422
	resp.RequireStatus(t, 422)
	if got := string(resp.Body); got != `{"error":"twitch does not know that channel"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestUpdateStream_ReturnsBadGateway_WhenTwitchIsDown(t *testing.T) {
	// given a listed Twitch channel and a failing Twitch
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.Twitch.Status = 500
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I point it at another login
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist", "channel": "emberfist_tv"})

	// then I expect a 502
	resp.RequireStatus(t, 502)
	if got := string(resp.Body); got != `{"error":"twitch could not be reached, try again"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestUpdateStream_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a listed channel and a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "member-1", "Member")

	// when I rename the channel
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Hijacked", "channel": "emberfist"})

	// then I expect a 403
	resp.RequireStatus(t, 403)
}

func TestUpdateStream_ReturnsNotFound_WhenTheChannelDoesNotExist(t *testing.T) {
	// given an officer and no channels
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I update an unknown channel
	resp := srv.Put(t, "/api/streams/"+emberfistID, map[string]any{"streamerName": "Emberfist", "channel": "emberfist"})

	// then I expect a 404
	resp.RequireStatus(t, 404)
}

func TestDeleteStream_RemovesTheChannel_WhenOfficer(t *testing.T) {
	// given three listed channels
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I remove Emberfist
	resp := srv.Delete(t, "/api/streams/"+emberfistID)

	// then I expect a 204 and only the other two left
	resp.RequireStatus(t, 204)
	var names []string
	for _, row := range storedStreams(t, db) {
		names = append(names, row.StreamerName)
	}
	if diff := cmp.Diff([]string{"Moonveil", "Thundermane"}, names); diff != "" {
		t.Errorf("unexpected remaining streams (-want +got):\n%s", diff)
	}
}

func TestDeleteStream_ReturnsNotFound_WhenTheChannelDoesNotExist(t *testing.T) {
	// given an officer and no channels
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I remove an unknown channel
	resp := srv.Delete(t, "/api/streams/"+emberfistID)

	// then I expect a 404
	resp.RequireStatus(t, 404)
}

func TestCreateStream_StoresTheChannelId_WhenGivenAYouTubeHandle(t *testing.T) {
	// given YouTube knows the handle @Thundermane
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.YouTube.AddChannel(testutil.YouTubeChannel{ID: youTubeID, Handle: "@Thundermane", AvatarURL: "https://yt3.example/thundermane.jpg"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add the channel by handle, without the @
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "youtube", "channel": "thundermane", "streamerName": "Thundermane"})

	// then I expect the channel to be stored under its ID, with the avatar
	resp.RequireStatus(t, 201)
	wantStored := []storedStream{{
		StreamerName: "Thundermane", ChannelURL: "https://www.youtube.com/@Thundermane", YouTubeID: ptr(youTubeID), YouTubeHandle: ptr("@Thundermane"),
		ProfileImageURL: ptr("https://yt3.example/thundermane.jpg"), Status: "approved",
	}}
	if diff := cmp.Diff(wantStored, storedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestCreateStream_ReturnsUnprocessable_WhenYouTubeDoesNotKnowTheHandle(t *testing.T) {
	// given YouTube knows no handles
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a mistyped handle
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "youtube", "channel": "@thundermaen", "streamerName": "Thundermane"})

	// then I expect a 422 and nothing stored
	resp.RequireStatus(t, 422)
	if got := string(resp.Body); got != `{"error":"youtube does not know that channel"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := storedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestCreateStream_ReturnsBadGateway_WhenYouTubeIsDown(t *testing.T) {
	// given YouTube is failing
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.YouTube.Status = 500
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a channel by handle
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "youtube", "channel": "@thundermane", "streamerName": "Thundermane"})

	// then I expect a 502 and nothing stored
	resp.RequireStatus(t, 502)
	if got := string(resp.Body); got != `{"error":"youtube could not be reached, try again"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := storedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestUpdateStream_KeepsLiveState_WhenTheHandleResolvesToTheSameChannel(t *testing.T) {
	// given a live YouTube channel and a handle that resolves to the same channel ID
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	db.MustExec(`UPDATE streams SET is_live = true, viewer_count = 55 WHERE id = '` + thundermaneID + `'`)
	srv.YouTube.AddChannel(testutil.YouTubeChannel{ID: youTubeID, Handle: "@Thundermane"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I save the entry with the handle in place of the ID
	resp := srv.Put(t, "/api/streams/"+thundermaneID, map[string]any{"streamerName": "Thundermane", "channel": "@thundermane"})

	// then I expect the channel to be unchanged and still live
	resp.RequireStatus(t, 200)
	var live struct {
		IsLive      bool `db:"is_live"`
		ViewerCount int  `db:"viewer_count"`
	}
	if err := db.Get(&live, `SELECT is_live, viewer_count FROM streams WHERE id = $1`, thundermaneID); err != nil {
		t.Fatalf("select stream: %v", err)
	}
	if diff := cmp.Diff(struct {
		IsLive      bool `db:"is_live"`
		ViewerCount int  `db:"viewer_count"`
	}{true, 55}, live); diff != "" {
		t.Errorf("unexpected live state (-want +got):\n%s", diff)
	}
}

func TestCreateStream_ReturnsUnprocessable_WhenYouTubeDoesNotKnowTheChannelId(t *testing.T) {
	// given YouTube knows no channels
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I add a channel ID that does not exist
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "youtube", "channel": youTubeID, "streamerName": "Thundermane"})

	// then I expect a 422 and nothing stored
	resp.RequireStatus(t, 422)
	if rows := storedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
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

type reviewStamp struct {
	ReviewedBy *string    `db:"reviewed_by"`
	ReviewedAt *time.Time `db:"reviewed_at"`
}

func storedReviewStamp(t *testing.T, db *sqlx.DB, id string) reviewStamp {
	t.Helper()
	var stamp reviewStamp
	if err := db.Get(&stamp, `SELECT reviewed_by::text AS reviewed_by, reviewed_at FROM streams WHERE id = $1`, id); err != nil {
		t.Fatalf("select review stamp: %v", err)
	}
	return stamp
}

func TestResolveStream_RecordsTheOfficerAndTime_WhenOfficerDecides(t *testing.T) {
	// given a pending submission
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedPendingSubmission(t, db, srv)
	var officerID string
	if err := db.Get(&officerID, `SELECT id::text FROM users WHERE discord_id = 'officer-1'`); err != nil {
		t.Fatalf("select officer: %v", err)
	}

	// when I decline it
	resp := srv.Patch(t, "/api/streams/"+emberfistID, map[string]any{"status": "declined"})

	// then I expect the row stamped with me and the current time
	resp.RequireStatus(t, 200)
	want := reviewStamp{ReviewedBy: &officerID, ReviewedAt: &testutil.FixedNow}
	if diff := cmp.Diff(want, storedReviewStamp(t, db, emberfistID)); diff != "" {
		t.Errorf("unexpected review stamp (-want +got):\n%s", diff)
	}
}

func TestListManagedStreams_ReturnsOwnerNameAndDeclineReason_WhenAMemberSubmissionWasDeclined(t *testing.T) {
	// given a member's declined submission
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	owner := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status, decline_reason, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'declined', 'That is your alt', $1)`, owner.ID)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I list the channels as an officer
	resp := srv.Get(t, "/api/streams/manage")

	// then I expect the submission with its owner's name and the decline reason
	resp.RequireStatus(t, 200)
	var got []managedStreamJSON
	resp.DecodeJSON(t, &got)
	want := []managedStreamJSON{{
		ID: emberfistID, StreamerName: "Emberfist", Platform: "twitch", Channel: "emberfist", ChannelURL: "https://twitch.tv/emberfist",
		OwnerName: ptr("Ember"), DeclineReason: "That is your alt", Status: "declined",
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected managed streams (-want +got):\n%s", diff)
	}
}
