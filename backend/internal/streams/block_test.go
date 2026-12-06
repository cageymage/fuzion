package streams_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/testutil"
	"github.com/cageymage/fuzion/backend/internal/twitch"
)

type blockJSON struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	UserName  *string `json:"userName"`
	Platform  *string `json:"platform"`
	Channel   *string `json:"channel"`
	Reason    string  `json:"reason"`
	CreatedAt string  `json:"createdAt"`
}

func decodeBlock(t *testing.T, resp testutil.Response) blockJSON {
	t.Helper()
	var block blockJSON
	resp.DecodeJSON(t, &block)
	if block.ID == "" || block.CreatedAt == "" {
		t.Errorf("expected the block to have an id and a creation time, got %q", resp.Body)
	}
	block.ID, block.CreatedAt = "", ""
	return block
}

func seedSubmission(t *testing.T, db *sqlx.DB, srv *testutil.Server) {
	t.Helper()
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	owner := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id, status, owner_user_id)
		VALUES ('`+emberfistID+`', 'Emberfist', '', 'https://twitch.tv/emberfist', 'emberfist', '1001', 'pending', $1)`, owner.ID)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
}

func TestBlockSubmitter_BlocksTheMemberAndDeclinesTheirPendingChannels_WhenOfficerBlocksFromASubmission(t *testing.T) {
	// given a pending submission from a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)

	// when I block its submitter
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "user", "reason": "Spam"})

	// then I expect a 201 for a user block and the submission declined without a reason
	resp.RequireStatus(t, 201)
	want := blockJSON{Kind: "user", UserName: ptr("Ember"), Reason: "Spam"}
	if diff := cmp.Diff(want, decodeBlock(t, resp)); diff != "" {
		t.Errorf("unexpected block (-want +got):\n%s", diff)
	}
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "declined", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestSubmitStream_ReturnsForbidden_WhenTheMemberIsBlocked(t *testing.T) {
	// given a member an officer has blocked
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	member := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO stream_blocks (user_id) VALUES ($1)`, member.ID)

	// when I submit a channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 403 and nothing stored
	resp.RequireStatus(t, 403)
	if got := string(resp.Body); got != `{"error":"you cannot submit channels"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestBlockSubmitter_ReturnsConflict_WhenTheChannelHasNoSubmitter(t *testing.T) {
	// given an officer-entered channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedManagedStreams(db)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block its submitter
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "user"})

	// then I expect a 409
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"that channel has no submitter to block"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestBlockChannel_BlocksTheChannelAndDeclinesPendingSubmissions_WhenOfficerBlocksFromASubmission(t *testing.T) {
	// given a pending submission of Emberfist
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)

	// when I block its channel
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "channel", "reason": "Not a guild member"})

	// then I expect a channel block labelled with the login and the submission declined
	resp.RequireStatus(t, 201)
	want := blockJSON{Kind: "channel", Platform: ptr("twitch"), Channel: ptr("emberfist"), Reason: "Not a guild member"}
	if diff := cmp.Diff(want, decodeBlock(t, resp)); diff != "" {
		t.Errorf("unexpected block (-want +got):\n%s", diff)
	}
	wantStored := []submittedStream{{StreamerName: "Emberfist", TwitchLogin: ptr("emberfist"), TwitchUserID: ptr("1001"), Status: "declined", OwnerName: ptr("Ember")}}
	if diff := cmp.Diff(wantStored, submittedStreams(t, db)); diff != "" {
		t.Errorf("unexpected stored streams (-want +got):\n%s", diff)
	}
}

func TestSubmitStream_ReturnsForbidden_WhenTheChannelIsBlockedUnderItsOldLogin(t *testing.T) {
	// given Twitch account 1001 is blocked and has since been renamed
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)
	srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "channel"}).RequireStatus(t, 201)
	db.MustExec(`DELETE FROM streams`)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist_renamed"})
	srv.LoginAs(t, "member-2", "Someone", testutil.InDiscordServer())

	// when a member submits the renamed login
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist_renamed", "Emberfist"))

	// then I expect a 403 and nothing stored
	resp.RequireStatus(t, 403)
	if got := string(resp.Body); got != `{"error":"that channel cannot be submitted"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestBlockSubmitter_RecordsTheOfficerAndTime_OnTheDeclinedSubmission(t *testing.T) {
	// given a pending submission from a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)
	var officerID string
	if err := db.Get(&officerID, `SELECT id::text FROM users WHERE discord_id = 'officer-1'`); err != nil {
		t.Fatalf("select officer: %v", err)
	}

	// when I block its submitter
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "user"})

	// then I expect the declined submission to be stamped with me and the current time
	resp.RequireStatus(t, 201)
	want := reviewStamp{ReviewedBy: &officerID, ReviewedAt: &testutil.FixedNow}
	if diff := cmp.Diff(want, storedReviewStamp(t, db, emberfistID)); diff != "" {
		t.Errorf("unexpected review stamp (-want +got):\n%s", diff)
	}
}

func TestBlockFromStream_ReturnsBadRequest_WhenScopeIsUnknown(t *testing.T) {
	// given a pending submission from a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)

	// when I block it with an unknown scope
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "everyone"})

	// then I expect a 400 naming the scope
	resp.RequireStatus(t, 400)
	if got := string(resp.Body); got != `{"error":"scope: must be user or channel"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestBlockChannel_ReturnsConflict_WhenTheTwitchUserIDIsNotKnown(t *testing.T) {
	// given a pending Twitch submission with no stored Twitch user ID
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedPendingSubmission(t, db, srv)

	// when I block its channel
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "channel"})

	// then I expect a 409 asking to wait for the next sync
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"that channel's Twitch ID is not known yet, try again after the next sync"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestBlockChannel_DeclinesThePendingSubmission_WhenOfficerBlocksAYouTubeSubmission(t *testing.T) {
	// given a pending YouTube submission from a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	owner := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO streams (id, streamer_name, game_name, channel_url, youtube_channel_id, youtube_handle, status, owner_user_id)
		VALUES ('`+thundermaneID+`', 'Thundermane', '', 'https://www.youtube.com/@Thundermane', '`+youTubeID+`', '@Thundermane', 'pending', $1)`, owner.ID)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block its channel
	resp := srv.Post(t, "/api/streams/"+thundermaneID+"/block", map[string]any{"scope": "channel"})

	// then I expect a channel block labelled with the handle and the submission declined
	resp.RequireStatus(t, 201)
	want := blockJSON{Kind: "channel", Platform: ptr("youtube"), Channel: ptr("@Thundermane")}
	if diff := cmp.Diff(want, decodeBlock(t, resp)); diff != "" {
		t.Errorf("unexpected block (-want +got):\n%s", diff)
	}
	var status string
	if err := db.Get(&status, `SELECT status FROM streams WHERE id = $1`, thundermaneID); err != nil {
		t.Fatalf("select status: %v", err)
	}
	if status != "declined" {
		t.Errorf("expected the submission to be declined, got %q", status)
	}
}

func TestBlockChannelByName_ReturnsTheBlock_WhenTheLoginIsTyped(t *testing.T) {
	// given Twitch knows the login and an officer
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block the channel by name
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "Emberfist", "reason": "Impersonator"})

	// then I expect a channel block labelled with the lowercased login
	resp.RequireStatus(t, 201)
	want := blockJSON{Kind: "channel", Platform: ptr("twitch"), Channel: ptr("emberfist"), Reason: "Impersonator"}
	if diff := cmp.Diff(want, decodeBlock(t, resp)); diff != "" {
		t.Errorf("unexpected block (-want +got):\n%s", diff)
	}
}

func TestBlockChannelByName_BlocksByChannelID_WhenAYouTubeHandleIsTyped(t *testing.T) {
	// given YouTube knows the handle @Thundermane
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.YouTube.AddChannel(testutil.YouTubeChannel{ID: youTubeID, Handle: "@Thundermane"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block the channel by its handle
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "youtube", "channel": "@thundermane"})

	// then I expect the block stored under the channel ID
	resp.RequireStatus(t, 201)
	var key string
	if err := db.Get(&key, `SELECT channel_key FROM stream_blocks`); err != nil {
		t.Fatalf("select block: %v", err)
	}
	if key != youTubeID {
		t.Errorf("expected the block to be keyed on %q, got %q", youTubeID, key)
	}
}

func TestBlockChannelByName_ReturnsBadRequest_WhenTheReasonIsTooLong(t *testing.T) {
	// given Twitch knows the login and an officer
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block the channel with a 501-character reason
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "emberfist", "reason": strings.Repeat("x", 501)})

	// then I expect a 400 naming the reason
	resp.RequireStatus(t, 400)
	if got := string(resp.Body); got != `{"error":"reason: must be at most 500 characters"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestCreateStream_ReturnsCreated_WhenTheChannelIsBlocked(t *testing.T) {
	// given a blocked Twitch channel
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
	srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "emberfist"}).RequireStatus(t, 201)

	// when I add the channel directly
	resp := srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": "emberfist", "streamerName": "Emberfist"})

	// then I expect a 201, since blocks only stop member submissions
	resp.RequireStatus(t, 201)
}

func TestSubmitStream_ReturnsForbidden_WhenTheYouTubeChannelIsBlocked(t *testing.T) {
	// given a blocked YouTube channel
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.YouTube.AddChannel(testutil.YouTubeChannel{ID: youTubeID, Handle: "@Thundermane"})
	db.MustExec(`INSERT INTO stream_blocks (platform, channel_key) VALUES ('youtube', $1)`, youTubeID)
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I submit the channel by its handle
	resp := srv.Post(t, "/api/me/streams", map[string]any{"platform": "youtube", "channel": "@Thundermane", "streamerName": "Thundermane"})

	// then I expect a 403 and nothing stored
	resp.RequireStatus(t, 403)
	if got := string(resp.Body); got != `{"error":"that channel cannot be submitted"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
	if rows := submittedStreams(t, db); len(rows) != 0 {
		t.Errorf("expected no streams to be stored, got %+v", rows)
	}
}

func TestBlockChannelByName_ReturnsUnprocessable_WhenTwitchDoesNotKnowTheLogin(t *testing.T) {
	// given a Twitch that knows no one
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block a mistyped login
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "nobody"})

	// then I expect a 422
	resp.RequireStatus(t, 422)
}

func TestBlockChannelByName_ReturnsConflict_WhenTheChannelIsAlreadyBlocked(t *testing.T) {
	// given a blocked channel
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
	srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "emberfist"}).RequireStatus(t, 201)

	// when I block it again
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "emberfist"})

	// then I expect a 409
	resp.RequireStatus(t, 409)
	if got := string(resp.Body); got != `{"error":"that is already blocked"}`+"\n" {
		t.Errorf("unexpected body %q", got)
	}
}

func TestListBlocks_ReturnsUserAndChannelBlocks_WhenOfficer(t *testing.T) {
	// given a user block and a newer channel block
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	member := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	db.MustExec(`INSERT INTO stream_blocks (user_id, reason, created_at) VALUES ($1, 'Spam', '2026-03-01T00:00:00Z')`, member.ID)
	db.MustExec(`INSERT INTO stream_blocks (platform, channel_key, channel_label, created_at) VALUES ('twitch', '1001', 'emberfist', '2026-03-02T00:00:00Z')`)
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I list the blocks
	resp := srv.Get(t, "/api/streams/blocks")

	// then I expect both, newest first
	resp.RequireStatus(t, 200)
	var got []blockJSON
	resp.DecodeJSON(t, &got)
	for i := range got {
		got[i].ID, got[i].CreatedAt = "", ""
	}
	want := []blockJSON{
		{Kind: "channel", Platform: ptr("twitch"), Channel: ptr("emberfist")},
		{Kind: "user", UserName: ptr("Ember"), Reason: "Spam"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected blocks (-want +got):\n%s", diff)
	}
}

func TestDeleteBlock_RemovesTheBlock_WhenOfficerUnblocks(t *testing.T) {
	// given a blocked member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	member := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	var blockID string
	if err := db.Get(&blockID, `INSERT INTO stream_blocks (user_id) VALUES ($1) RETURNING id`, member.ID); err != nil {
		t.Fatalf("insert block: %v", err)
	}
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I remove the block
	resp := srv.Delete(t, "/api/streams/blocks/"+blockID)

	// then I expect a 204 and no blocks left
	resp.RequireStatus(t, 204)
	var remaining int
	if err := db.Get(&remaining, `SELECT count(*) FROM stream_blocks`); err != nil {
		t.Fatalf("count blocks: %v", err)
	}
	if remaining != 0 {
		t.Errorf("expected no blocks, got %d", remaining)
	}
}

func TestSubmitStream_ReturnsCreated_WhenTheMemberWasUnblocked(t *testing.T) {
	// given a member whose block an officer has lifted
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	member := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	var blockID string
	if err := db.Get(&blockID, `INSERT INTO stream_blocks (user_id) VALUES ($1) RETURNING id`, member.ID); err != nil {
		t.Fatalf("insert block: %v", err)
	}
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())
	srv.Delete(t, "/api/streams/blocks/"+blockID).RequireStatus(t, 204)
	srv.SwitchTo(t, member)

	// when I submit a channel
	resp := srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist"))

	// then I expect a 201
	resp.RequireStatus(t, 201)
}

func TestDeleteBlock_ReturnsNotFound_WhenTheBlockDoesNotExist(t *testing.T) {
	// given an officer and no blocks
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I remove an unknown block
	resp := srv.Delete(t, "/api/streams/blocks/"+emberfistID)

	// then I expect a 404
	resp.RequireStatus(t, 404)
}

func TestListBlocks_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a member
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I list blocks
	resp := srv.Get(t, "/api/streams/blocks")

	// then I expect a 403
	resp.RequireStatus(t, 403)
}

func TestBlockChannelByName_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I block a channel by name
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "emberfist"})

	// then I expect a 403 and no block stored
	resp.RequireStatus(t, 403)
	var blocks int
	if err := db.Get(&blocks, `SELECT count(*) FROM stream_blocks`); err != nil {
		t.Fatalf("count blocks: %v", err)
	}
	if blocks != 0 {
		t.Errorf("expected no blocks, got %d", blocks)
	}
}

func TestBlockFromStream_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a pending submission and a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)
	srv.LoginAs(t, "member-2", "Someone", testutil.InDiscordServer())

	// when I block the submission's channel
	resp := srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "channel"})

	// then I expect a 403 and the submission still pending
	resp.RequireStatus(t, 403)
	var status string
	if err := db.Get(&status, `SELECT status FROM streams WHERE id = $1`, emberfistID); err != nil {
		t.Fatalf("select status: %v", err)
	}
	if status != "pending" {
		t.Errorf("expected the submission to stay pending, got %q", status)
	}
}

func TestDeleteBlock_ReturnsForbidden_WhenMember(t *testing.T) {
	// given a blocked channel and a member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	var blockID string
	if err := db.Get(&blockID, `INSERT INTO stream_blocks (platform, channel_key) VALUES ('twitch', '1001') RETURNING id`); err != nil {
		t.Fatalf("insert block: %v", err)
	}
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I remove the block
	resp := srv.Delete(t, "/api/streams/blocks/"+blockID)

	// then I expect a 403 and the block kept
	resp.RequireStatus(t, 403)
	var blocks int
	if err := db.Get(&blocks, `SELECT count(*) FROM stream_blocks`); err != nil {
		t.Fatalf("count blocks: %v", err)
	}
	if blocks != 1 {
		t.Errorf("expected the block to be kept, got %d blocks", blocks)
	}
}
