package streams

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/cageymage/fuzion/backend/internal/twitch"
	"github.com/cageymage/fuzion/backend/internal/youtube"
)

type Stream struct {
	ID              uuid.UUID `db:"id"            json:"id"`
	StreamerName    string    `db:"streamer_name" json:"streamerName"`
	GameName        string    `db:"game_name"     json:"gameName"`
	Title           string    `db:"stream_title"  json:"title"`
	ViewerCount     int       `db:"viewer_count"  json:"viewerCount"`
	ThumbnailURL    *string   `db:"thumbnail_url" json:"thumbnailUrl"`
	AvatarURL       *string   `db:"profile_image_url" json:"avatarUrl"`
	ChannelURL      string    `db:"channel_url"   json:"channelUrl"`
	IsLive          bool      `db:"is_live"       json:"isLive"`
	IsLiveOtherGame bool      `db:"is_live_other_game" json:"isLiveOtherGame"`
	Platform        string    `db:"platform"      json:"platform"`
}

// Rows without a youtube_channel_id are Twitch channels, including hand-entered
// ones that predate the YouTube sync.
const selectStream = `
	SELECT id, streamer_name, game_name, stream_title, viewer_count, thumbnail_url, profile_image_url, channel_url, is_live, is_live_other_game,
		CASE WHEN youtube_channel_id IS NOT NULL THEN 'youtube' ELSE 'twitch' END AS platform
	FROM streams
	WHERE status = 'approved'`

// The column each platform's sync matches its channel IDs against. Only these
// constants are ever interpolated into SQL.
const (
	twitchColumn  = "twitch_login"
	youTubeColumn = "youtube_channel_id"
)

type liveDetails struct {
	ViewerCount  int
	GameName     string
	ThumbnailURL string
	Title        string
	InGuildGame  bool
}

type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

func (r *Repo) ListLive(ctx context.Context) ([]Stream, error) {
	const query = selectStream + `
		AND is_live
		ORDER BY viewer_count DESC`

	live := []Stream{}
	if err := r.db.SelectContext(ctx, &live, query); err != nil {
		return nil, fmt.Errorf("select live streams: %w", err)
	}
	return live, nil
}

func (r *Repo) LinkedLogins(ctx context.Context) ([]string, error) {
	logins := []string{}
	if err := r.db.SelectContext(ctx, &logins, `SELECT twitch_login FROM streams WHERE status = 'approved' AND twitch_login IS NOT NULL ORDER BY twitch_login`); err != nil {
		return nil, fmt.Errorf("select twitch logins: %w", err)
	}
	return logins, nil
}

func (r *Repo) YouTubeChannelIDs(ctx context.Context) ([]string, error) {
	ids := []string{}
	if err := r.db.SelectContext(ctx, &ids, `SELECT youtube_channel_id FROM streams WHERE status = 'approved' AND youtube_channel_id IS NOT NULL ORDER BY youtube_channel_id`); err != nil {
		return nil, fmt.Errorf("select youtube channel ids: %w", err)
	}
	return ids, nil
}

// Only rows with a twitch_login are touched: YouTube and hand-entered channels are not
// managed by the Twitch sync.
func (r *Repo) UpdateLiveStatus(ctx context.Context, live map[string]twitch.LiveStream) error {
	details := make(map[string]liveDetails, len(live))
	for login, s := range live {
		details[login] = liveDetails{ViewerCount: s.ViewerCount, GameName: s.GameName, ThumbnailURL: s.ThumbnailURL, Title: s.Title, InGuildGame: s.GameID == twitch.WorldOfWarcraftGameID}
	}
	return r.updateLiveStatus(ctx, twitchColumn, details)
}

// Only rows with a youtube_channel_id are touched. YouTube has no game category, so
// every live stream counts as in the guild's game and the game name is left blank.
func (r *Repo) UpdateYouTubeLiveStatus(ctx context.Context, live map[string]youtube.LiveStream) error {
	details := make(map[string]liveDetails, len(live))
	for channelID, s := range live {
		details[channelID] = liveDetails{ViewerCount: s.ViewerCount, ThumbnailURL: s.ThumbnailURL, Title: s.Title, InGuildGame: true}
	}
	return r.updateLiveStatus(ctx, youTubeColumn, details)
}

func (r *Repo) updateLiveStatus(ctx context.Context, column string, live map[string]liveDetails) (err error) {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin live status update: %w", err)
	}
	defer func() {
		if err != nil {
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				err = errors.Join(err, fmt.Errorf("rollback live status update: %w", rollbackErr))
			}
		}
	}()

	liveIDs := make([]string, 0, len(live))
	for id := range live {
		liveIDs = append(liveIDs, id)
	}

	markOffline := fmt.Sprintf(`
		UPDATE streams SET is_live = false, is_live_other_game = false, viewer_count = 0, stream_title = ''
		WHERE %[1]s IS NOT NULL AND NOT (%[1]s = ANY($1))`, column)
	if _, err := tx.ExecContext(ctx, markOffline, liveIDs); err != nil {
		return fmt.Errorf("mark unreturned channels offline: %w", err)
	}

	markLive := fmt.Sprintf(`
		UPDATE streams SET is_live = $6, is_live_other_game = NOT $6, viewer_count = $2, game_name = $3, thumbnail_url = $4, stream_title = $5
		WHERE %s = $1`, column)
	for id, d := range live {
		if _, err := tx.ExecContext(ctx, markLive, id, d.ViewerCount, d.GameName, d.ThumbnailURL, d.Title, d.InGuildGame); err != nil {
			return fmt.Errorf("mark %s live: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit live status update: %w", err)
	}
	return nil
}

func (r *Repo) UpdateProfileImages(ctx context.Context, avatars map[string]string) error {
	return r.updateAvatars(ctx, twitchColumn, avatars)
}

func (r *Repo) UpdateYouTubeAvatars(ctx context.Context, avatars map[string]string) error {
	return r.updateAvatars(ctx, youTubeColumn, avatars)
}

func (r *Repo) updateAvatars(ctx context.Context, column string, avatars map[string]string) error {
	ids := make([]string, 0, len(avatars))
	urls := make([]string, 0, len(avatars))
	for id, url := range avatars {
		ids = append(ids, id)
		urls = append(urls, url)
	}

	query := fmt.Sprintf(`
		UPDATE streams SET profile_image_url = v.url
		FROM unnest($1::text[], $2::text[]) AS v(id, url)
		WHERE streams.%s = v.id`, column)
	if _, err := r.db.ExecContext(ctx, query, ids, urls); err != nil {
		return fmt.Errorf("update profile images: %w", err)
	}
	return nil
}

func (r *Repo) ListAll(ctx context.Context) ([]Stream, error) {
	const query = selectStream + `
		ORDER BY is_live DESC, streamer_name ASC`

	all := []Stream{}
	if err := r.db.SelectContext(ctx, &all, query); err != nil {
		return nil, fmt.Errorf("select all streams: %w", err)
	}
	return all, nil
}

const uniqueViolationCode = "23505"

const (
	ownerPlatformIndex  = "streams_owner_platform_key"
	blockedUserIndex    = "stream_blocks_user_key"
	blockedChannelIndex = "stream_blocks_channel_key"
)

type ManagedStream struct {
	ID            uuid.UUID  `db:"id"             json:"id"`
	StreamerName  string     `db:"streamer_name"  json:"streamerName"`
	Platform      string     `db:"platform"       json:"platform"`
	Channel       string     `db:"channel"        json:"channel"`
	Handle        *string    `db:"handle"         json:"handle"`
	ChannelURL    string     `db:"channel_url"    json:"channelUrl"`
	Status        string     `db:"status"         json:"status"`
	OwnerID       *uuid.UUID `db:"owner_user_id"  json:"-"`
	OwnerName     *string    `db:"owner_name"     json:"ownerName"`
	DeclineReason string     `db:"decline_reason" json:"declineReason"`
	// CanVerify is set only on a member's own list: the channel is a pending Twitch
	// channel and verification is configured.
	CanVerify bool `db:"-" json:"canVerify"`
}

// ChannelDetails is everything stored about a channel an officer enters. TwitchUserID
// and AvatarURL are nil for YouTube channels.
type ChannelDetails struct {
	Platform      string
	Channel       string
	StreamerName  string
	ChannelURL    string
	TwitchUserID  *string
	AvatarURL     *string
	YouTubeHandle *string
}

const selectManaged = `
	SELECT s.id, s.streamer_name, s.channel_url, s.status, s.youtube_handle AS handle, s.owner_user_id, s.decline_reason, u.username AS owner_name,
		CASE WHEN s.youtube_channel_id IS NOT NULL THEN 'youtube' ELSE 'twitch' END AS platform,
		COALESCE(s.youtube_channel_id, s.twitch_login, '') AS channel
	FROM streams s
	LEFT JOIN users u ON u.id = s.owner_user_id`

func (r *Repo) ListManaged(ctx context.Context) ([]ManagedStream, error) {
	managed := []ManagedStream{}
	if err := r.db.SelectContext(ctx, &managed, selectManaged+` ORDER BY s.streamer_name, s.id`); err != nil {
		return nil, fmt.Errorf("select managed streams: %w", err)
	}
	return managed, nil
}

func (r *Repo) ListOwnedBy(ctx context.Context, userID uuid.UUID) ([]ManagedStream, error) {
	owned := []ManagedStream{}
	if err := r.db.SelectContext(ctx, &owned, selectManaged+` WHERE s.owner_user_id = $1 ORDER BY s.streamer_name, s.id`, userID); err != nil {
		return nil, fmt.Errorf("select streams owned by %s: %w", userID, err)
	}
	return owned, nil
}

func (r *Repo) CountPending(ctx context.Context) (int, error) {
	var n int
	if err := r.db.GetContext(ctx, &n, `SELECT count(*) FROM streams WHERE status = 'pending'`); err != nil {
		return 0, fmt.Errorf("count pending streams: %w", err)
	}
	return n, nil
}

func (r *Repo) Get(ctx context.Context, id uuid.UUID) (ManagedStream, error) {
	var managed ManagedStream
	err := r.db.GetContext(ctx, &managed, selectManaged+` WHERE s.id = $1`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ManagedStream{}, ErrNotFound
	}
	if err != nil {
		return ManagedStream{}, fmt.Errorf("select stream: %w", err)
	}
	return managed, nil
}

// Insert adds a channel with the given status; ownerID is nil for channels officers enter.
func (r *Repo) Insert(ctx context.Context, id uuid.UUID, d ChannelDetails, ownerID *uuid.UUID, status string) (ManagedStream, error) {
	if err := insertStream(ctx, r.db, id, d, ownerID, status); err != nil {
		return ManagedStream{}, err
	}
	return r.Get(ctx, id)
}

func insertStream(ctx context.Context, q sqlx.ExecerContext, id uuid.UUID, d ChannelDetails, ownerID *uuid.UUID, status string) error {
	const query = `
		INSERT INTO streams (id, streamer_name, game_name, channel_url, twitch_login, twitch_user_id, youtube_channel_id, profile_image_url, youtube_handle, owner_user_id, status)
		VALUES ($1, $2, '', $3, $4, $5, $6, $7, $8, $9, $10)`

	twitchLogin, youTubeID := channelColumns(d)
	if _, err := q.ExecContext(ctx, query, id, d.StreamerName, d.ChannelURL, twitchLogin, d.TwitchUserID, youTubeID, d.AvatarURL, d.YouTubeHandle, ownerID, status); err != nil {
		return mapUniqueViolation(fmt.Errorf("insert stream: %w", err))
	}
	return nil
}

func (r *Repo) Rename(ctx context.Context, id uuid.UUID, name string) (ManagedStream, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE streams SET streamer_name = $2 WHERE id = $1`, id, name)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("rename stream: %w", err)
	}
	if err := requireAffected(res); err != nil {
		return ManagedStream{}, err
	}
	return r.Get(ctx, id)
}

// Replace points the row at a different channel on the same platform and clears the
// live state the old channel had, so the next sync starts from a clean slate. A
// non-nil status also sets the status and clears the decline reason and review stamp.
func (r *Repo) Replace(ctx context.Context, id uuid.UUID, d ChannelDetails, status *string) (ManagedStream, error) {
	if err := replaceStream(ctx, r.db, id, d, status); err != nil {
		return ManagedStream{}, err
	}
	return r.Get(ctx, id)
}

func replaceStream(ctx context.Context, q sqlx.ExecerContext, id uuid.UUID, d ChannelDetails, status *string) error {
	const query = `
		UPDATE streams
		SET streamer_name = $2, channel_url = $3, twitch_login = $4, twitch_user_id = $5, youtube_channel_id = $6, profile_image_url = $7, youtube_handle = $8,
			status = COALESCE($9, status), decline_reason = CASE WHEN $9::text IS NULL THEN decline_reason ELSE '' END,
			reviewed_by = CASE WHEN $9::text IS NULL THEN reviewed_by END, reviewed_at = CASE WHEN $9::text IS NULL THEN reviewed_at END,
			is_live = false, is_live_other_game = false, viewer_count = 0, stream_title = '', game_name = '', thumbnail_url = NULL
		WHERE id = $1`

	twitchLogin, youTubeID := channelColumns(d)
	res, err := q.ExecContext(ctx, query, id, d.StreamerName, d.ChannelURL, twitchLogin, d.TwitchUserID, youTubeID, d.AvatarURL, d.YouTubeHandle, status)
	if err != nil {
		return mapUniqueViolation(fmt.Errorf("replace stream channel: %w", err))
	}
	return requireAffected(res)
}

// SaveSubmission files a member's channel as pending, reusing their declined row when
// replaceID is set. The block checks run under the same lock as AddBlock, so a block
// added at the same moment either sees this row and declines it, or stops it here.
func (r *Repo) SaveSubmission(ctx context.Context, replaceID *uuid.UUID, d ChannelDetails, ownerID uuid.UUID, channelKey string) (ManagedStream, error) {
	id := uuid.New()
	if replaceID != nil {
		id = *replaceID
	}
	err := r.withBlockLock(ctx, func(tx *sqlx.Tx) error {
		userBlocked, err := isUserBlocked(ctx, tx, ownerID)
		if err != nil {
			return err
		}
		if userBlocked {
			return ErrSubmitterBlocked
		}
		channelBlocked, err := isChannelBlocked(ctx, tx, d.Platform, channelKey)
		if err != nil {
			return err
		}
		if channelBlocked {
			return ErrChannelBlocked
		}
		if replaceID != nil {
			pending := StatusPending
			return replaceStream(ctx, tx, id, d, &pending)
		}
		return insertStream(ctx, tx, id, d, &ownerID, StatusPending)
	})
	if err != nil {
		return ManagedStream{}, err
	}
	return r.Get(ctx, id)
}

func (r *Repo) SetStatus(ctx context.Context, id uuid.UUID, status, declineReason string, reviewer uuid.UUID, reviewedAt time.Time) (ManagedStream, error) {
	const query = `
		UPDATE streams SET status = $2, decline_reason = $3, reviewed_by = $4, reviewed_at = $5
		WHERE id = $1 AND status = 'pending'`

	res, err := r.db.ExecContext(ctx, query, id, status, declineReason, reviewer, reviewedAt)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("set stream status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return ManagedStream{}, fmt.Errorf("count affected rows: %w", err)
	}
	if n == 0 {
		return ManagedStream{}, ErrNotPending
	}
	return r.Get(ctx, id)
}

// ApproveVerified approves a pending channel only while it is still stored with the
// Twitch account that signed in. An officer can change the channel while the member
// is on Twitch, and the approval must not carry over to a channel nobody proved.
func (r *Repo) ApproveVerified(ctx context.Context, id uuid.UUID, twitchUserID string, reviewedAt time.Time) (ManagedStream, error) {
	const query = `
		UPDATE streams SET status = 'approved', decline_reason = '', reviewed_by = NULL, reviewed_at = $3
		WHERE id = $1 AND status = 'pending' AND twitch_user_id = $2`

	res, err := r.db.ExecContext(ctx, query, id, twitchUserID, reviewedAt)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("approve verified stream: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return ManagedStream{}, fmt.Errorf("count affected rows: %w", err)
	}
	if n == 1 {
		return r.Get(ctx, id)
	}
	current, err := r.Get(ctx, id)
	if err != nil {
		return ManagedStream{}, err
	}
	if current.Status != StatusPending {
		return ManagedStream{}, ErrNotPending
	}
	return ManagedStream{}, ErrTwitchMismatch
}

func (r *Repo) Delete(ctx context.Context, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM streams WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete stream: %w", err)
	}
	return requireAffected(res)
}

// DeleteUnapprovedOwnedBy checks owner and status in the same statement as the delete,
// so an approval that lands at the same moment cannot be undone by a withdrawal.
func (r *Repo) DeleteUnapprovedOwnedBy(ctx context.Context, id, ownerID uuid.UUID) (bool, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM streams WHERE id = $1 AND owner_user_id = $2 AND status <> 'approved'`, id, ownerID)
	if err != nil {
		return false, fmt.Errorf("delete own stream: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count affected rows: %w", err)
	}
	return n > 0, nil
}

func channelColumns(d ChannelDetails) (twitchLogin, youTubeID *string) {
	if d.Platform == PlatformYouTube {
		return nil, &d.Channel
	}
	return &d.Channel, nil
}

func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("count affected rows: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func mapUniqueViolation(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
		switch pgErr.ConstraintName {
		case ownerPlatformIndex:
			return fmt.Errorf("%w: %w", ErrAlreadySubmitted, err)
		case blockedUserIndex, blockedChannelIndex:
			return fmt.Errorf("%w: %w", ErrAlreadyBlocked, err)
		}
		return fmt.Errorf("%w: %w", ErrChannelExists, err)
	}
	return err
}

type TwitchIdentity struct {
	ID           uuid.UUID `db:"id"`
	Login        string    `db:"twitch_login"`
	TwitchUserID *string   `db:"twitch_user_id"`
}

func (r *Repo) TwitchIdentities(ctx context.Context) ([]TwitchIdentity, error) {
	identities := []TwitchIdentity{}
	if err := r.db.SelectContext(ctx, &identities, `SELECT id, twitch_login, twitch_user_id FROM streams WHERE status = 'approved' AND twitch_login IS NOT NULL ORDER BY twitch_login`); err != nil {
		return nil, fmt.Errorf("select twitch identities: %w", err)
	}
	return identities, nil
}

func (r *Repo) UpdateTwitchIdentity(ctx context.Context, id uuid.UUID, userID, login string) error {
	const query = `UPDATE streams SET twitch_user_id = $2, twitch_login = $3, channel_url = 'https://twitch.tv/' || $3 WHERE id = $1`

	if _, err := r.db.ExecContext(ctx, query, id, userID, login); err != nil {
		return fmt.Errorf("update twitch identity: %w", err)
	}
	return nil
}

type Block struct {
	ID        uuid.UUID `db:"id"            json:"id"`
	Kind      string    `db:"kind"          json:"kind"`
	UserName  *string   `db:"user_name"     json:"userName"`
	Platform  *string   `db:"platform"      json:"platform"`
	Channel   *string   `db:"channel_label" json:"channel"`
	Reason    string    `db:"reason"        json:"reason"`
	CreatedAt time.Time `db:"created_at"    json:"createdAt"`
}

// NewBlock is a block on one member (UserID) or on one channel (Platform and ChannelKey,
// which is the Twitch user ID or the YouTube channel ID).
type NewBlock struct {
	ID           uuid.UUID
	UserID       *uuid.UUID
	Platform     *string
	ChannelKey   *string
	ChannelLabel string
	Reason       string
	CreatedBy    uuid.UUID
	CreatedAt    time.Time
}

// BlockTarget is what blocking a listed channel would block.
type BlockTarget struct {
	Platform     string     `db:"platform"`
	ChannelKey   string     `db:"channel_key"`
	ChannelLabel string     `db:"channel_label"`
	OwnerID      *uuid.UUID `db:"owner_user_id"`
}

const selectBlocks = `
	SELECT b.id, b.platform, NULLIF(b.channel_label, '') AS channel_label, b.reason, b.created_at, u.username AS user_name,
		CASE WHEN b.user_id IS NOT NULL THEN 'user' ELSE 'channel' END AS kind
	FROM stream_blocks b
	LEFT JOIN users u ON u.id = b.user_id`

func (r *Repo) ListBlocks(ctx context.Context) ([]Block, error) {
	blocks := []Block{}
	if err := r.db.SelectContext(ctx, &blocks, selectBlocks+` ORDER BY b.created_at DESC, b.id`); err != nil {
		return nil, fmt.Errorf("select stream blocks: %w", err)
	}
	return blocks, nil
}

func (r *Repo) getBlock(ctx context.Context, id uuid.UUID) (Block, error) {
	var block Block
	if err := r.db.GetContext(ctx, &block, selectBlocks+` WHERE b.id = $1`, id); err != nil {
		return Block{}, fmt.Errorf("select stream block: %w", err)
	}
	return block, nil
}

// withBlockLock runs fn in a transaction holding one advisory lock shared by adding a
// block and saving a submission, so neither can slip between the other's check and write.
// Both are rare, so serializing them costs nothing.
func (r *Repo) withBlockLock(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin stream block transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op once committed

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('stream-blocks'))`); err != nil {
		return fmt.Errorf("lock stream blocks: %w", err)
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit stream block transaction: %w", err)
	}
	return nil
}

// AddBlock stores the block and declines the pending submissions it covers, stamped
// with the blocking officer and time, so a block never exists beside a submission it
// should have stopped.
func (r *Repo) AddBlock(ctx context.Context, b NewBlock) (Block, error) {
	err := r.withBlockLock(ctx, func(tx *sqlx.Tx) error {
		const insert = `
			INSERT INTO stream_blocks (id, user_id, platform, channel_key, channel_label, reason, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
		if _, err := tx.ExecContext(ctx, insert, b.ID, b.UserID, b.Platform, b.ChannelKey, b.ChannelLabel, b.Reason, b.CreatedBy, b.CreatedAt); err != nil {
			return mapUniqueViolation(fmt.Errorf("insert stream block: %w", err))
		}

		const declinePending = `
			UPDATE streams SET status = 'declined', decline_reason = '', reviewed_by = $2, reviewed_at = $3
			WHERE status = 'pending' AND `
		var err error
		switch {
		case b.UserID != nil:
			_, err = tx.ExecContext(ctx, declinePending+`owner_user_id = $1`, *b.UserID, b.CreatedBy, b.CreatedAt)
		case *b.Platform == PlatformYouTube:
			_, err = tx.ExecContext(ctx, declinePending+`youtube_channel_id = $1`, *b.ChannelKey, b.CreatedBy, b.CreatedAt)
		default:
			_, err = tx.ExecContext(ctx, declinePending+`twitch_user_id = $1`, *b.ChannelKey, b.CreatedBy, b.CreatedAt)
		}
		if err != nil {
			return fmt.Errorf("decline blocked submissions: %w", err)
		}
		return nil
	})
	if err != nil {
		return Block{}, err
	}
	return r.getBlock(ctx, b.ID)
}

func (r *Repo) DeleteBlock(ctx context.Context, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM stream_blocks WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete stream block: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("count affected rows: %w", err)
	}
	if n == 0 {
		return ErrBlockNotFound
	}
	return nil
}

func (r *Repo) IsUserBlocked(ctx context.Context, userID uuid.UUID) (bool, error) {
	return isUserBlocked(ctx, r.db, userID)
}

func (r *Repo) IsChannelBlocked(ctx context.Context, platform, channelKey string) (bool, error) {
	return isChannelBlocked(ctx, r.db, platform, channelKey)
}

func isUserBlocked(ctx context.Context, q sqlx.QueryerContext, userID uuid.UUID) (bool, error) {
	var blocked bool
	if err := sqlx.GetContext(ctx, q, &blocked, `SELECT EXISTS (SELECT 1 FROM stream_blocks WHERE user_id = $1)`, userID); err != nil {
		return false, fmt.Errorf("check user block: %w", err)
	}
	return blocked, nil
}

func isChannelBlocked(ctx context.Context, q sqlx.QueryerContext, platform, channelKey string) (bool, error) {
	var blocked bool
	if err := sqlx.GetContext(ctx, q, &blocked, `SELECT EXISTS (SELECT 1 FROM stream_blocks WHERE platform = $1 AND channel_key = $2)`, platform, channelKey); err != nil {
		return false, fmt.Errorf("check channel block: %w", err)
	}
	return blocked, nil
}

func (r *Repo) BlockTargetOf(ctx context.Context, id uuid.UUID) (BlockTarget, error) {
	const query = `
		SELECT owner_user_id,
			CASE WHEN youtube_channel_id IS NOT NULL THEN 'youtube' ELSE 'twitch' END AS platform,
			COALESCE(youtube_channel_id, twitch_user_id, '') AS channel_key,
			COALESCE(youtube_handle, youtube_channel_id, twitch_login, '') AS channel_label
		FROM streams WHERE id = $1`

	var target BlockTarget
	err := r.db.GetContext(ctx, &target, query, id)
	if errors.Is(err, sql.ErrNoRows) {
		return BlockTarget{}, ErrNotFound
	}
	if err != nil {
		return BlockTarget{}, fmt.Errorf("select block target: %w", err)
	}
	return target, nil
}
