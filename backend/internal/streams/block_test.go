package streams_test

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/auth"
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

func TestBlockChannelByName_BlocksTheChannelAndStillLetsOfficersAddIt_WhenTheLoginIsTyped(t *testing.T) {
	// given Twitch knows the login and an officer
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I block the channel by name
	resp := srv.Post(t, "/api/streams/blocks", map[string]any{"platform": "twitch", "channel": "Emberfist", "reason": "Impersonator"})

	// then I expect a channel block, and an officer can still add the channel directly
	resp.RequireStatus(t, 201)
	want := blockJSON{Kind: "channel", Platform: ptr("twitch"), Channel: ptr("emberfist"), Reason: "Impersonator"}
	if diff := cmp.Diff(want, decodeBlock(t, resp)); diff != "" {
		t.Errorf("unexpected block (-want +got):\n%s", diff)
	}
	srv.Post(t, "/api/streams", map[string]any{"platform": "twitch", "channel": "emberfist", "streamerName": "Emberfist"}).RequireStatus(t, 201)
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
	// given a user block and a channel block
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	seedSubmission(t, db, srv)
	srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "user", "reason": "Spam"}).RequireStatus(t, 201)
	srv.Post(t, "/api/streams/"+emberfistID+"/block", map[string]any{"scope": "channel"}).RequireStatus(t, 201)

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

func TestDeleteBlock_LetsTheMemberSubmitAgain_WhenOfficerUnblocks(t *testing.T) {
	// given a blocked member
	db := testutil.DB(t)
	srv := testutil.NewServer(t, db)
	srv.Twitch.AddUser(twitch.User{ID: "1001", Login: "emberfist"})
	member := srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())
	var blockID string
	if err := db.Get(&blockID, `INSERT INTO stream_blocks (user_id) VALUES ($1) RETURNING id`, member.ID); err != nil {
		t.Fatalf("insert block: %v", err)
	}
	srv.LoginAs(t, "officer-1", "Officer", testutil.AsOfficer())

	// when I remove the block
	resp := srv.Delete(t, "/api/streams/blocks/"+blockID)

	// then I expect a 204 and the member's next submission to be accepted
	resp.RequireStatus(t, 204)
	srv.SetCookie(t, &http.Cookie{Name: auth.SessionCookieName, Value: "session-for-member-1", Path: "/"})
	srv.Post(t, "/api/me/streams", twitchSubmission("emberfist", "Emberfist")).RequireStatus(t, 201)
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

func TestBlocks_ReturnForbidden_WhenMember(t *testing.T) {
	// given a member
	srv := testutil.NewServer(t, testutil.DB(t))
	srv.LoginAs(t, "member-1", "Ember", testutil.InDiscordServer())

	// when I list blocks
	resp := srv.Get(t, "/api/streams/blocks")

	// then I expect a 403
	resp.RequireStatus(t, 403)
}
