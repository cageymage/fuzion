package streams_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/streams"
	"github.com/cageymage/fuzion/backend/internal/synclog"
	"github.com/cageymage/fuzion/backend/internal/testutil"
	"github.com/cageymage/fuzion/backend/internal/twitch"
	"github.com/cageymage/fuzion/backend/internal/youtube"
)

type streamRow struct {
	Login           string  `db:"twitch_login"`
	IsLive          bool    `db:"is_live"`
	IsLiveOtherGame bool    `db:"is_live_other_game"`
	ViewerCount     int     `db:"viewer_count"`
	GameName        string  `db:"game_name"`
	Title           string  `db:"stream_title"`
	ThumbnailURL    *string `db:"thumbnail_url"`
	ProfileImageURL *string `db:"profile_image_url"`
}

type syncLogRow struct {
	Source  string `db:"source"`
	Status  string `db:"status"`
	Message string `db:"message"`
}

func streamRows(t *testing.T, db *sqlx.DB) []streamRow {
	t.Helper()
	var rows []streamRow
	if err := db.Select(&rows, `SELECT twitch_login, is_live, is_live_other_game, viewer_count, game_name, stream_title, thumbnail_url, profile_image_url FROM streams ORDER BY twitch_login`); err != nil {
		t.Fatalf("select streams: %v", err)
	}
	return rows
}

func syncLogRows(t *testing.T, db *sqlx.DB) []syncLogRow {
	t.Helper()
	var rows []syncLogRow
	if err := db.Select(&rows, `SELECT source, status, message FROM sync_log ORDER BY id`); err != nil {
		t.Fatalf("select sync_log: %v", err)
	}
	return rows
}

func fakeTwitch(t *testing.T, streamsStatus int, live, users []map[string]any) twitch.Config {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"access_token": "app-token"})
	})
	mux.HandleFunc("GET /helix/streams", func(w http.ResponseWriter, r *http.Request) {
		if streamsStatus != http.StatusOK {
			http.Error(w, "twitch is down", streamsStatus)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": live})
	})
	mux.HandleFunc("GET /helix/users", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": users})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return twitch.Config{ClientID: "id", ClientSecret: "secret", BaseURL: srv.URL, AuthURL: srv.URL}
}

func newSyncTwitch(db *sqlx.DB, cfg twitch.Config) *streams.SyncTwitch {
	return streams.NewSyncTwitch(streams.NewRepo(db), twitch.NewClient(cfg, nil), synclog.NewRepo(db))
}

func TestUpdateLiveStatus_MarksReturnedChannelsLiveAndOthersOffline(t *testing.T) {
	// given one channel that was live and one that was offline
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, thumbnail_url, channel_url, is_live, twitch_login)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Emberfist', 'World of Warcraft', 'Old title', 310, 'https://cdn.example/old.jpg', 'https://twitch.tv/emberfist', true, 'emberfist'),
			('22222222-2222-2222-2222-222222222222', 'Thundermane', '', '', 0, NULL, 'https://twitch.tv/thundermane', false, 'thundermane')`)

	// when I apply a Twitch result in which only Thundermane is live
	err := streams.NewRepo(db).UpdateLiveStatus(context.Background(), map[string]twitch.LiveStream{
		"thundermane": {Login: "thundermane", GameID: twitch.WorldOfWarcraftGameID, GameName: "World of Warcraft", Title: "New title", ViewerCount: 1240, ThumbnailURL: "https://cdn.example/new.jpg"},
	})

	// then I expect Thundermane live with fresh details and Emberfist offline with no viewers or title
	if err != nil {
		t.Fatalf("UpdateLiveStatus: %v", err)
	}
	newThumbnail := "https://cdn.example/new.jpg"
	oldThumbnail := "https://cdn.example/old.jpg"
	want := []streamRow{
		{Login: "emberfist", IsLive: false, ViewerCount: 0, GameName: "World of Warcraft", Title: "", ThumbnailURL: &oldThumbnail},
		{Login: "thundermane", IsLive: true, ViewerCount: 1240, GameName: "World of Warcraft", Title: "New title", ThumbnailURL: &newThumbnail},
	}
	if diff := cmp.Diff(want, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestUpdateLiveStatus_ClearsTitle_WhenChannelGoesOffline(t *testing.T) {
	// given a live channel with a title
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, channel_url, is_live, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Emberfist', 'World of Warcraft', 'Mythic progress', 310, 'https://twitch.tv/emberfist', true, 'emberfist')`)

	// when I apply a Twitch result with nobody live
	err := streams.NewRepo(db).UpdateLiveStatus(context.Background(), map[string]twitch.LiveStream{})

	// then I expect the title to be empty
	if err != nil {
		t.Fatalf("UpdateLiveStatus: %v", err)
	}
	var title string
	if err := db.Get(&title, `SELECT stream_title FROM streams`); err != nil {
		t.Fatalf("select stream_title: %v", err)
	}
	if title != "" {
		t.Errorf("stream_title = %q, want it cleared", title)
	}
}

func TestUpdateLiveStatus_LeavesChannelsWithoutTwitchLoginUntouched(t *testing.T) {
	// given a live channel that has no twitch login recorded
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, viewer_count, thumbnail_url, channel_url, is_live, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Manual', 'World of Warcraft', 50, NULL, 'https://example.com/manual', true, NULL)`)

	// when I apply a Twitch result with nobody live
	err := streams.NewRepo(db).UpdateLiveStatus(context.Background(), map[string]twitch.LiveStream{})

	// then I expect the manually managed channel to stay live
	if err != nil {
		t.Fatalf("UpdateLiveStatus: %v", err)
	}
	var isLive bool
	if err := db.Get(&isLive, `SELECT is_live FROM streams`); err != nil {
		t.Fatalf("select is_live: %v", err)
	}
	if !isLive {
		t.Errorf("expected the channel without a twitch login to stay live")
	}
}

func TestSyncTwitch_FlipsIsLiveAndWritesOkSyncLog_WhenTwitchReturnsLiveChannel(t *testing.T) {
	// given an offline channel and a Twitch that reports it live
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, viewer_count, thumbnail_url, channel_url, is_live, twitch_login)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Thundermane', '', 0, NULL, 'https://twitch.tv/thundermane', false, 'thundermane'),
			('22222222-2222-2222-2222-222222222222', 'Moonveil', '', 0, NULL, 'https://twitch.tv/moonveil', false, 'moonveil')`)
	cfg := fakeTwitch(t, http.StatusOK, []map[string]any{{
		"user_login":    "Thundermane",
		"game_id":       twitch.WorldOfWarcraftGameID,
		"game_name":     "World of Warcraft",
		"title":         "Mythic Queen Ansurek progress",
		"viewer_count":  1240,
		"thumbnail_url": "https://cdn.example/thumb-{width}x{height}.jpg",
	}}, []map[string]any{
		{"id": "1001", "login": "thundermane", "profile_image_url": "https://cdn.example/thundermane-avatar.png"},
		{"id": "1002", "login": "moonveil", "profile_image_url": "https://cdn.example/moonveil-avatar.png"},
	})

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect Thundermane live, Moonveil offline, both with avatars, and an ok sync_log row
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	thumbnail := "https://cdn.example/thumb-440x248.jpg"
	thundermaneAvatar := "https://cdn.example/thundermane-avatar.png"
	moonveilAvatar := "https://cdn.example/moonveil-avatar.png"
	wantStreams := []streamRow{
		{Login: "moonveil", IsLive: false, ViewerCount: 0, GameName: "", ThumbnailURL: nil, ProfileImageURL: &moonveilAvatar},
		{Login: "thundermane", IsLive: true, ViewerCount: 1240, GameName: "World of Warcraft", Title: "Mythic Queen Ansurek progress", ThumbnailURL: &thumbnail, ProfileImageURL: &thundermaneAvatar},
	}
	if diff := cmp.Diff(wantStreams, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
	wantLog := []syncLogRow{{Source: "twitch", Status: "ok", Message: "1 of 2 channels live"}}
	if diff := cmp.Diff(wantLog, syncLogRows(t, db)); diff != "" {
		t.Errorf("unexpected sync_log (-want +got):\n%s", diff)
	}
}

func TestSyncTwitch_WritesErrorSyncLog_WhenTwitchIsDown(t *testing.T) {
	// given a live channel and a Twitch that answers 500
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, thumbnail_url, channel_url, is_live, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Thundermane', 'World of Warcraft', 'Still here', 1240, NULL, 'https://twitch.tv/thundermane', true, 'thundermane')`)
	cfg := fakeTwitch(t, http.StatusInternalServerError, nil, nil)

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect an error, an error sync_log row, and the streams table untouched
	if err == nil {
		t.Fatal("expected Run to return an error when Twitch is down")
	}
	rows := syncLogRows(t, db)
	if len(rows) != 1 || rows[0].Source != "twitch" || rows[0].Status != "error" || rows[0].Message == "" {
		t.Errorf("expected one twitch error sync_log row with a message, got %+v", rows)
	}
	wantStreams := []streamRow{{Login: "thundermane", IsLive: true, ViewerCount: 1240, GameName: "World of Warcraft", Title: "Still here", ThumbnailURL: nil}}
	if diff := cmp.Diff(wantStreams, streamRows(t, db)); diff != "" {
		t.Errorf("expected streams to be untouched (-want +got):\n%s", diff)
	}
}

func TestUpdateProfileImages_StoresAvatarsForKnownLoginsOnly(t *testing.T) {
	// given two channels, one of which already has an avatar
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, viewer_count, thumbnail_url, channel_url, is_live, twitch_login, profile_image_url)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 0, NULL, 'https://twitch.tv/emberfist', false, 'emberfist', 'https://cdn.example/emberfist-old.png'),
			('22222222-2222-2222-2222-222222222222', 'Thundermane', '', 0, NULL, 'https://twitch.tv/thundermane', false, 'thundermane', NULL)`)

	// when I store an avatar for Thundermane only
	err := streams.NewRepo(db).UpdateProfileImages(context.Background(), map[string]string{
		"thundermane": "https://cdn.example/thundermane.png",
	})

	// then I expect Thundermane's avatar stored and Emberfist's kept
	if err != nil {
		t.Fatalf("UpdateProfileImages: %v", err)
	}
	emberfistAvatar := "https://cdn.example/emberfist-old.png"
	thundermaneAvatar := "https://cdn.example/thundermane.png"
	want := []streamRow{
		{Login: "emberfist", ProfileImageURL: &emberfistAvatar},
		{Login: "thundermane", ProfileImageURL: &thundermaneAvatar},
	}
	if diff := cmp.Diff(want, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestUpdateLiveStatus_MarksStreamerOtherGame_WhenPlayingNonWowGame(t *testing.T) {
	// given an offline channel
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, is_live, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Thundermane', '', 'https://twitch.tv/thundermane', false, 'thundermane')`)

	// when I apply a Twitch result in which Thundermane is live in another game
	err := streams.NewRepo(db).UpdateLiveStatus(context.Background(), map[string]twitch.LiveStream{
		"thundermane": {Login: "thundermane", GameID: "512710", GameName: "Call of Duty: Warzone", Title: "Warzone night", ViewerCount: 87, ThumbnailURL: "https://cdn.example/cod.jpg"},
	})

	// then I expect them flagged as live in another game, not live in WoW, with their current details
	if err != nil {
		t.Fatalf("UpdateLiveStatus: %v", err)
	}
	thumbnail := "https://cdn.example/cod.jpg"
	want := []streamRow{
		{Login: "thundermane", IsLive: false, IsLiveOtherGame: true, ViewerCount: 87, GameName: "Call of Duty: Warzone", Title: "Warzone night", ThumbnailURL: &thumbnail},
	}
	if diff := cmp.Diff(want, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestUpdateLiveStatus_ClearsOtherGameFlag_WhenStreamerGoesOffline(t *testing.T) {
	// given a channel flagged as live in another game
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, channel_url, is_live, is_live_other_game, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Thundermane', 'Call of Duty: Warzone', 'Warzone night', 87, 'https://twitch.tv/thundermane', false, true, 'thundermane')`)

	// when I apply a Twitch result with nobody live
	err := streams.NewRepo(db).UpdateLiveStatus(context.Background(), map[string]twitch.LiveStream{})

	// then I expect both live flags to be false
	if err != nil {
		t.Fatalf("UpdateLiveStatus: %v", err)
	}
	want := []streamRow{
		{Login: "thundermane", IsLive: false, IsLiveOtherGame: false, ViewerCount: 0, GameName: "Call of Duty: Warzone", Title: ""},
	}
	if diff := cmp.Diff(want, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

type youTubeRow struct {
	ChannelID       string  `db:"youtube_channel_id"`
	IsLive          bool    `db:"is_live"`
	IsLiveOtherGame bool    `db:"is_live_other_game"`
	ViewerCount     int     `db:"viewer_count"`
	GameName        string  `db:"game_name"`
	Title           string  `db:"stream_title"`
	ThumbnailURL    *string `db:"thumbnail_url"`
	ProfileImageURL *string `db:"profile_image_url"`
}

func youTubeRows(t *testing.T, db *sqlx.DB) []youTubeRow {
	t.Helper()
	var rows []youTubeRow
	if err := db.Select(&rows, `SELECT youtube_channel_id, is_live, is_live_other_game, viewer_count, game_name, stream_title, thumbnail_url, profile_image_url FROM streams WHERE youtube_channel_id IS NOT NULL ORDER BY youtube_channel_id`); err != nil {
		t.Fatalf("select youtube streams: %v", err)
	}
	return rows
}

func newSyncYouTube(db *sqlx.DB, fake *testutil.FakeYouTube) *streams.SyncYouTube {
	client := youtube.NewClient(youtube.Config{APIKey: testutil.YouTubeAPIKey, BaseURL: fake.URL}, fake.Client())
	return streams.NewSyncYouTube(streams.NewRepo(db), client, synclog.NewRepo(db))
}

func TestUpdateYouTubeLiveStatus_MarksReturnedChannelsLiveAndOthersOffline(t *testing.T) {
	// given one YouTube channel that was live and one that was offline
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, thumbnail_url, channel_url, is_live, youtube_channel_id)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 'Old title', 310, 'https://i.ytimg.example/old.jpg', 'https://www.youtube.com/@emberfist', true, 'UCemberfist'),
			('22222222-2222-2222-2222-222222222222', 'Moonveil', '', '', 0, NULL, 'https://www.youtube.com/@moonveil', false, 'UCmoonveil')`)

	// when I apply a YouTube result in which only Moonveil is live
	err := streams.NewRepo(db).UpdateYouTubeLiveStatus(context.Background(), map[string]youtube.LiveStream{
		"UCmoonveil": {ChannelID: "UCmoonveil", VideoID: "live-1", Title: "Forever raid night", ViewerCount: 88, ThumbnailURL: "https://i.ytimg.example/new.jpg"},
	})

	// then I expect Moonveil live in the guild's game and Emberfist offline with no viewers or title
	if err != nil {
		t.Fatalf("UpdateYouTubeLiveStatus: %v", err)
	}
	oldThumbnail := "https://i.ytimg.example/old.jpg"
	newThumbnail := "https://i.ytimg.example/new.jpg"
	want := []youTubeRow{
		{ChannelID: "UCemberfist", IsLive: false, ViewerCount: 0, Title: "", ThumbnailURL: &oldThumbnail},
		{ChannelID: "UCmoonveil", IsLive: true, IsLiveOtherGame: false, ViewerCount: 88, Title: "Forever raid night", ThumbnailURL: &newThumbnail},
	}
	if diff := cmp.Diff(want, youTubeRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestUpdateLiveStatus_LeavesYouTubeChannelsUntouched(t *testing.T) {
	// given a live YouTube channel
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, channel_url, is_live, youtube_channel_id)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Moonveil', '', 'Forever raid night', 88, 'https://www.youtube.com/@moonveil', true, 'UCmoonveil')`)

	// when I apply a Twitch result with nobody live
	err := streams.NewRepo(db).UpdateLiveStatus(context.Background(), map[string]twitch.LiveStream{})

	// then I expect the YouTube channel to stay live with its details
	if err != nil {
		t.Fatalf("UpdateLiveStatus: %v", err)
	}
	want := []youTubeRow{{ChannelID: "UCmoonveil", IsLive: true, ViewerCount: 88, Title: "Forever raid night"}}
	if diff := cmp.Diff(want, youTubeRows(t, db)); diff != "" {
		t.Errorf("expected the YouTube channel untouched (-want +got):\n%s", diff)
	}
}

func TestUpdateYouTubeLiveStatus_LeavesTwitchChannelsUntouched(t *testing.T) {
	// given a live Twitch channel
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, channel_url, is_live, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Thundermane', 'World of Warcraft', 'Mythic progress', 1240, 'https://twitch.tv/thundermane', true, 'thundermane')`)

	// when I apply a YouTube result with nobody live
	err := streams.NewRepo(db).UpdateYouTubeLiveStatus(context.Background(), map[string]youtube.LiveStream{})

	// then I expect the Twitch channel to stay live with its details
	if err != nil {
		t.Fatalf("UpdateYouTubeLiveStatus: %v", err)
	}
	want := []streamRow{{Login: "thundermane", IsLive: true, ViewerCount: 1240, GameName: "World of Warcraft", Title: "Mythic progress"}}
	if diff := cmp.Diff(want, streamRows(t, db)); diff != "" {
		t.Errorf("expected the Twitch channel untouched (-want +got):\n%s", diff)
	}
}

func TestSyncYouTube_FlipsIsLiveAndWritesOkSyncLog_WhenYouTubeReturnsLiveChannel(t *testing.T) {
	// given two offline YouTube channels, one of which YouTube reports live
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, viewer_count, channel_url, is_live, youtube_channel_id)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 0, 'https://www.youtube.com/@emberfist', false, 'UCemberfist'),
			('22222222-2222-2222-2222-222222222222', 'Moonveil', '', 0, 'https://www.youtube.com/@moonveil', false, 'UCmoonveil')`)
	fake := testutil.NewFakeYouTube(t)
	fake.AddChannel(testutil.YouTubeChannel{ID: "UCemberfist", AvatarURL: "https://yt3.example/emberfist.jpg", Uploads: []testutil.YouTubeUpload{
		{ID: "live-1", Title: "Forever raid night", Live: true, Viewers: 312, ThumbnailURL: "https://i.ytimg.example/live-1.jpg"},
	}})
	fake.AddChannel(testutil.YouTubeChannel{ID: "UCmoonveil", AvatarURL: "https://yt3.example/moonveil.jpg", Uploads: []testutil.YouTubeUpload{
		{ID: "vod-1", Title: "Last week's highlights"},
	}})

	// when the YouTube sync runs
	err := newSyncYouTube(db, fake).Run(context.Background())

	// then I expect Emberfist live, Moonveil offline, both with avatars, and an ok sync_log row
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	thumbnail := "https://i.ytimg.example/live-1.jpg"
	emberfistAvatar := "https://yt3.example/emberfist.jpg"
	moonveilAvatar := "https://yt3.example/moonveil.jpg"
	wantStreams := []youTubeRow{
		{ChannelID: "UCemberfist", IsLive: true, ViewerCount: 312, Title: "Forever raid night", ThumbnailURL: &thumbnail, ProfileImageURL: &emberfistAvatar},
		{ChannelID: "UCmoonveil", IsLive: false, ProfileImageURL: &moonveilAvatar},
	}
	if diff := cmp.Diff(wantStreams, youTubeRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
	wantLog := []syncLogRow{{Source: "youtube", Status: "ok", Message: "1 of 2 channels live"}}
	if diff := cmp.Diff(wantLog, syncLogRows(t, db)); diff != "" {
		t.Errorf("unexpected sync_log (-want +got):\n%s", diff)
	}
}

func TestSyncYouTube_WritesErrorSyncLog_WhenYouTubeIsDown(t *testing.T) {
	// given a live YouTube channel and a YouTube that answers 503
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, stream_title, viewer_count, channel_url, is_live, youtube_channel_id)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Moonveil', '', 'Still here', 88, 'https://www.youtube.com/@moonveil', true, 'UCmoonveil')`)
	fake := testutil.NewFakeYouTube(t)
	fake.Status = http.StatusServiceUnavailable

	// when the YouTube sync runs
	err := newSyncYouTube(db, fake).Run(context.Background())

	// then I expect an error, an error sync_log row, and the streams table untouched
	if err == nil {
		t.Fatal("expected Run to return an error when YouTube is down")
	}
	rows := syncLogRows(t, db)
	if len(rows) != 1 || rows[0].Source != "youtube" || rows[0].Status != "error" || rows[0].Message == "" {
		t.Errorf("expected one youtube error sync_log row with a message, got %+v", rows)
	}
	wantStreams := []youTubeRow{{ChannelID: "UCmoonveil", IsLive: true, ViewerCount: 88, Title: "Still here"}}
	if diff := cmp.Diff(wantStreams, youTubeRows(t, db)); diff != "" {
		t.Errorf("expected streams to be untouched (-want +got):\n%s", diff)
	}
}

func TestSyncYouTube_WritesErrorSyncLogNamingQuota_WhenQuotaIsExceeded(t *testing.T) {
	// given a YouTube channel and a YouTube project whose daily quota is spent
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, is_live, youtube_channel_id)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Moonveil', '', 'https://www.youtube.com/@moonveil', false, 'UCmoonveil')`)
	fake := testutil.NewFakeYouTube(t)
	fake.QuotaExceeded = true

	// when the YouTube sync runs
	err := newSyncYouTube(db, fake).Run(context.Background())

	// then I expect an error sync_log row whose message says the quota ran out
	if err == nil {
		t.Fatal("expected Run to return an error when the quota is exceeded")
	}
	rows := syncLogRows(t, db)
	if len(rows) != 1 || rows[0].Status != "error" || !strings.Contains(rows[0].Message, "quotaExceeded") {
		t.Errorf("expected one error sync_log row mentioning quotaExceeded, got %+v", rows)
	}
}

type identityRow struct {
	Login        string  `db:"twitch_login"`
	TwitchUserID *string `db:"twitch_user_id"`
	ChannelURL   string  `db:"channel_url"`
}

func identityRows(t *testing.T, db *sqlx.DB) []identityRow {
	t.Helper()
	var rows []identityRow
	if err := db.Select(&rows, `SELECT twitch_login, twitch_user_id, channel_url FROM streams ORDER BY twitch_login`); err != nil {
		t.Fatalf("select streams: %v", err)
	}
	return rows
}

func TestSyncTwitch_FollowsTheNewLogin_WhenTheAccountWasRenamed(t *testing.T) {
	// given a channel stored under its old login and Twitch reporting the same account ID under a new one
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', '1001')`)
	cfg := fakeTwitch(t, http.StatusOK, nil, []map[string]any{{"id": "1001", "login": "emberfist_tv", "profile_image_url": ""}})

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect the stored login and channel URL to follow the rename
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []identityRow{{Login: "emberfist_tv", TwitchUserID: ptr("1001"), ChannelURL: "https://twitch.tv/emberfist_tv"}}
	if diff := cmp.Diff(want, identityRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestSyncTwitch_StoresTheUserId_WhenTheChannelHasNone(t *testing.T) {
	// given a hand-entered channel with no Twitch user ID
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist')`)
	cfg := fakeTwitch(t, http.StatusOK, nil, []map[string]any{{"id": "1001", "login": "emberfist", "profile_image_url": ""}})

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect the user ID to be stored and the login left alone
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []identityRow{{Login: "emberfist", TwitchUserID: ptr("1001"), ChannelURL: "https://twitch.tv/emberfist"}}
	if diff := cmp.Diff(want, identityRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestSyncTwitch_SkipsChannels_WhenTheyAreNotApproved(t *testing.T) {
	// given a pending channel with no user ID
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, status)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', 'pending')`)
	cfg := fakeTwitch(t, http.StatusOK, nil, []map[string]any{{"id": "1001", "login": "emberfist", "profile_image_url": ""}})

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect the channel to be left untouched
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []identityRow{{Login: "emberfist", ChannelURL: "https://twitch.tv/emberfist"}}
	if diff := cmp.Diff(want, identityRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
}

func TestSyncTwitch_StillUpdatesLiveStatus_WhenARenamedAccountCannotBeStored(t *testing.T) {
	// given Emberfist renamed to emberfist_tv, a login another row already holds
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id)
		VALUES
			('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', '1001'),
			('22222222-2222-2222-2222-222222222222', 'Emberfist TV', '', 'https://twitch.tv/emberfist_tv', 'emberfist_tv', NULL)`)
	cfg := fakeTwitch(t, http.StatusOK,
		[]map[string]any{{"user_login": "emberfist_tv", "game_id": twitch.WorldOfWarcraftGameID, "game_name": "World of Warcraft", "title": "Raid night", "viewer_count": 80}},
		[]map[string]any{{"id": "1001", "login": "emberfist_tv", "profile_image_url": "https://cdn.example/emberfist.png"}})

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect both rows to keep their identity, the live one marked live, and an ok sync_log row naming the skipped rows
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	avatar := "https://cdn.example/emberfist.png"
	wantStreams := []streamRow{
		{Login: "emberfist", IsLive: false, ProfileImageURL: &avatar},
		{Login: "emberfist_tv", IsLive: true, ViewerCount: 80, GameName: "World of Warcraft", Title: "Raid night", ThumbnailURL: ptr(""), ProfileImageURL: &avatar},
	}
	if diff := cmp.Diff(wantStreams, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
	wantIdentities := []identityRow{
		{Login: "emberfist", TwitchUserID: ptr("1001"), ChannelURL: "https://twitch.tv/emberfist"},
		{Login: "emberfist_tv", ChannelURL: "https://twitch.tv/emberfist_tv"},
	}
	if diff := cmp.Diff(wantIdentities, identityRows(t, db)); diff != "" {
		t.Errorf("unexpected identities (-want +got):\n%s", diff)
	}
	wantLog := []syncLogRow{{Source: "twitch", Status: "ok", Message: "1 of 2 channels live; Twitch account of 2 channels not stored"}}
	if diff := cmp.Diff(wantLog, syncLogRows(t, db)); diff != "" {
		t.Errorf("unexpected sync_log (-want +got):\n%s", diff)
	}
}

func TestSyncTwitch_StillUpdatesLiveStatus_WhenTheAccountLookupFails(t *testing.T) {
	// given an offline channel and a Twitch whose users endpoint answers 503 while its streams endpoint reports the channel live
	db := testutil.DB(t)
	db.MustExec(`
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', '1001')`)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"access_token": "app-token"})
	})
	mux.HandleFunc("GET /helix/users", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "twitch is down", http.StatusServiceUnavailable)
	})
	mux.HandleFunc("GET /helix/streams", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"user_login": "emberfist", "game_id": twitch.WorldOfWarcraftGameID, "game_name": "World of Warcraft", "title": "Raid night", "viewer_count": 80},
		}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := twitch.Config{ClientID: "id", ClientSecret: "secret", BaseURL: srv.URL, AuthURL: srv.URL}

	// when the Twitch sync runs
	err := newSyncTwitch(db, cfg).Run(context.Background())

	// then I expect the channel marked live and an ok sync_log row saying accounts were not refreshed
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	wantStreams := []streamRow{
		{Login: "emberfist", IsLive: true, ViewerCount: 80, GameName: "World of Warcraft", Title: "Raid night", ThumbnailURL: ptr("")},
	}
	if diff := cmp.Diff(wantStreams, streamRows(t, db)); diff != "" {
		t.Errorf("unexpected streams (-want +got):\n%s", diff)
	}
	wantLog := []syncLogRow{{Source: "twitch", Status: "ok", Message: "1 of 1 channels live; accounts and avatars not refreshed: ask twitch for accounts by id: fetch twitch users: GET /helix/users: unexpected status 503: twitch is down"}}
	if diff := cmp.Diff(wantLog, syncLogRows(t, db)); diff != "" {
		t.Errorf("unexpected sync_log (-want +got):\n%s", diff)
	}
}
