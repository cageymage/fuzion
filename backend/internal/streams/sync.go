package streams

import (
	"context"
	"errors"
	"fmt"

	"github.com/cageymage/fuzion/backend/internal/synclog"
	"github.com/cageymage/fuzion/backend/internal/twitch"
	"github.com/cageymage/fuzion/backend/internal/youtube"
)

const (
	twitchSyncSource  = "twitch"
	youTubeSyncSource = "youtube"
)

type SyncTwitch struct {
	repo    *Repo
	twitch  *twitch.Client
	syncLog *synclog.Repo
}

func NewSyncTwitch(repo *Repo, client *twitch.Client, syncLog *synclog.Repo) *SyncTwitch {
	return &SyncTwitch{repo: repo, twitch: client, syncLog: syncLog}
}

func (j *SyncTwitch) Run(ctx context.Context) error {
	message, err := j.sync(ctx)
	if err != nil {
		if logErr := j.syncLog.Record(ctx, twitchSyncSource, synclog.StatusError, err.Error()); logErr != nil {
			return errors.Join(err, logErr)
		}
		return err
	}
	return j.syncLog.Record(ctx, twitchSyncSource, synclog.StatusOK, message)
}

func (j *SyncTwitch) sync(ctx context.Context) (string, error) {
	if err := j.refreshIdentities(ctx); err != nil {
		return "", fmt.Errorf("refresh twitch identities: %w", err)
	}

	logins, err := j.repo.LinkedLogins(ctx)
	if err != nil {
		return "", fmt.Errorf("list channels to check: %w", err)
	}

	liveStreams, err := j.twitch.LiveStreams(ctx, logins)
	if err != nil {
		return "", fmt.Errorf("ask twitch who is live: %w", err)
	}

	avatars, err := j.twitch.Avatars(ctx, logins)
	if err != nil {
		return "", fmt.Errorf("ask twitch for avatars: %w", err)
	}

	live := make(map[string]twitch.LiveStream, len(liveStreams))
	for _, s := range liveStreams {
		live[s.Login] = s
	}
	if err := j.repo.UpdateLiveStatus(ctx, live); err != nil {
		return "", fmt.Errorf("store live status: %w", err)
	}
	if err := j.repo.UpdateProfileImages(ctx, avatars); err != nil {
		return "", fmt.Errorf("store avatars: %w", err)
	}
	return fmt.Sprintf("%d of %d channels live", len(live), len(logins)), nil
}

// Channels with a stored Twitch user ID are matched by it, so a renamed login is
// picked up; channels without one are matched by login and get the ID stored.
func (j *SyncTwitch) refreshIdentities(ctx context.Context) error {
	identities, err := j.repo.TwitchIdentities(ctx)
	if err != nil {
		return err
	}

	var ids, logins []string
	for _, identity := range identities {
		if identity.TwitchUserID != nil {
			ids = append(ids, *identity.TwitchUserID)
		} else {
			logins = append(logins, identity.Login)
		}
	}

	byID, err := j.twitch.UsersByID(ctx, ids)
	if err != nil {
		return fmt.Errorf("ask twitch for accounts by id: %w", err)
	}
	byLogin, err := j.twitch.Users(ctx, logins)
	if err != nil {
		return fmt.Errorf("ask twitch for accounts by login: %w", err)
	}
	accountsByID := make(map[string]twitch.User, len(byID))
	for _, u := range byID {
		accountsByID[u.ID] = u
	}
	accountsByLogin := make(map[string]twitch.User, len(byLogin))
	for _, u := range byLogin {
		accountsByLogin[u.Login] = u
	}

	for _, identity := range identities {
		var account twitch.User
		var found bool
		if identity.TwitchUserID != nil {
			account, found = accountsByID[*identity.TwitchUserID]
		} else {
			account, found = accountsByLogin[identity.Login]
		}
		if !found || (account.Login == identity.Login && identity.TwitchUserID != nil) {
			continue
		}
		if err := j.repo.UpdateTwitchIdentity(ctx, identity.ID, account.ID, account.Login); err != nil {
			return fmt.Errorf("store identity of %s: %w", identity.Login, err)
		}
	}
	return nil
}

type SyncYouTube struct {
	repo    *Repo
	youtube *youtube.Client
	syncLog *synclog.Repo
}

func NewSyncYouTube(repo *Repo, client *youtube.Client, syncLog *synclog.Repo) *SyncYouTube {
	return &SyncYouTube{repo: repo, youtube: client, syncLog: syncLog}
}

func (j *SyncYouTube) Run(ctx context.Context) error {
	message, err := j.sync(ctx)
	if err != nil {
		if logErr := j.syncLog.Record(ctx, youTubeSyncSource, synclog.StatusError, err.Error()); logErr != nil {
			return errors.Join(err, logErr)
		}
		return err
	}
	return j.syncLog.Record(ctx, youTubeSyncSource, synclog.StatusOK, message)
}

func (j *SyncYouTube) sync(ctx context.Context) (string, error) {
	channelIDs, err := j.repo.YouTubeChannelIDs(ctx)
	if err != nil {
		return "", fmt.Errorf("list channels to check: %w", err)
	}

	liveStreams, err := j.youtube.LiveStreams(ctx, channelIDs)
	if err != nil {
		return "", fmt.Errorf("ask youtube who is live: %w", err)
	}

	avatars, err := j.youtube.Avatars(ctx, channelIDs)
	if err != nil {
		return "", fmt.Errorf("ask youtube for avatars: %w", err)
	}

	live := make(map[string]youtube.LiveStream, len(liveStreams))
	for _, s := range liveStreams {
		live[s.ChannelID] = s
	}
	if err := j.repo.UpdateYouTubeLiveStatus(ctx, live); err != nil {
		return "", fmt.Errorf("store live status: %w", err)
	}
	if err := j.repo.UpdateYouTubeAvatars(ctx, avatars); err != nil {
		return "", fmt.Errorf("store avatars: %w", err)
	}
	return fmt.Sprintf("%d of %d channels live", len(live), len(channelIDs)), nil
}
