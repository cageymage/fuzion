package streams

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/cageymage/fuzion/backend/internal/twitch"
	"github.com/cageymage/fuzion/backend/internal/youtube"
)

const (
	PlatformTwitch  = "twitch"
	PlatformYouTube = "youtube"

	maxStreamerNameLength = 100
)

var (
	ErrNotFound           = errors.New("stream not found")
	ErrChannelExists      = errors.New("that channel is already listed")
	ErrTwitchUserNotFound = errors.New("twitch does not know that channel")
	ErrTwitchUnavailable  = errors.New("twitch could not be reached, try again")
	ErrYouTubeNotFound    = errors.New("youtube does not know that channel")
	ErrYouTubeUnavailable = errors.New("youtube could not be reached, try again")

	twitchLoginPattern   = regexp.MustCompile(`^[a-z0-9_]{1,25}$`)
	youTubeIDPattern     = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	youTubeHandlePattern = regexp.MustCompile(`^@?[A-Za-z0-9._-]{3,30}$`)
)

type ValidationError struct {
	Field   string
	Problem string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Problem
}

// TwitchUsers looks Twitch accounts up by login. A nil TwitchUsers means Twitch
// credentials are not configured, so Twitch channels cannot be added or changed.
type TwitchUsers interface {
	Users(ctx context.Context, logins []string) ([]twitch.User, error)
}

// YouTubeChannels looks a YouTube channel up by @handle or channel ID.
type YouTubeChannels interface {
	ChannelByHandle(ctx context.Context, handle string) (youtube.Channel, bool, error)
	ChannelByID(ctx context.Context, channelID string) (youtube.Channel, bool, error)
}

type SaveRequest struct {
	Platform     string `json:"platform"`
	Channel      string `json:"channel"`
	StreamerName string `json:"streamerName"`
}

type Service struct {
	repo        *Repo
	twitchUsers TwitchUsers
	youTube     YouTubeChannels
}

func NewService(repo *Repo, twitchUsers TwitchUsers, youTube YouTubeChannels) *Service {
	return &Service{repo: repo, twitchUsers: twitchUsers, youTube: youTube}
}

func (s *Service) LiveStreams(ctx context.Context) ([]Stream, error) {
	live, err := s.repo.ListLive(ctx)
	if err != nil {
		return nil, fmt.Errorf("live streams: %w", err)
	}
	return live, nil
}

func (s *Service) AllStreams(ctx context.Context) ([]Stream, error) {
	all, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("all streams: %w", err)
	}
	return all, nil
}

func (s *Service) ListManaged(ctx context.Context) ([]ManagedStream, error) {
	managed, err := s.repo.ListManaged(ctx)
	if err != nil {
		return nil, fmt.Errorf("managed streams: %w", err)
	}
	return managed, nil
}

func (s *Service) Create(ctx context.Context, req SaveRequest) (ManagedStream, error) {
	channel, name, err := validate(req.Platform, req.Channel, req.StreamerName)
	if err != nil {
		return ManagedStream{}, err
	}

	details, err := s.channelDetails(ctx, req.Platform, channel, name)
	if err != nil {
		return ManagedStream{}, err
	}
	created, err := s.repo.Insert(ctx, uuid.New(), details)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("add %s channel %s: %w", req.Platform, channel, err)
	}
	return created, nil
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, req SaveRequest) (ManagedStream, error) {
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("load stream %s: %w", id, err)
	}

	channel, name, err := validate(current.Platform, req.Channel, req.StreamerName)
	if err != nil {
		return ManagedStream{}, err
	}

	if channel == current.Channel {
		updated, err := s.repo.Rename(ctx, id, name)
		if err != nil {
			return ManagedStream{}, fmt.Errorf("rename stream %s: %w", id, err)
		}
		return updated, nil
	}

	details, err := s.channelDetails(ctx, current.Platform, channel, name)
	if err != nil {
		return ManagedStream{}, err
	}
	if details.Channel == current.Channel {
		updated, err := s.repo.Rename(ctx, id, name)
		if err != nil {
			return ManagedStream{}, fmt.Errorf("rename stream %s: %w", id, err)
		}
		return updated, nil
	}
	updated, err := s.repo.Replace(ctx, id, details)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("change channel of stream %s to %s: %w", id, channel, err)
	}
	return updated, nil
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete stream %s: %w", id, err)
	}
	return nil
}

func validate(platform, channel, name string) (string, string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", "", &ValidationError{Field: "streamerName", Problem: "is required"}
	case utf8.RuneCountInString(name) > maxStreamerNameLength:
		return "", "", &ValidationError{Field: "streamerName", Problem: fmt.Sprintf("must be at most %d characters", maxStreamerNameLength)}
	}

	channel = strings.TrimSpace(channel)
	switch platform {
	case PlatformTwitch:
		channel = strings.ToLower(channel)
		if !twitchLoginPattern.MatchString(channel) {
			return "", "", &ValidationError{Field: "channel", Problem: "must be a Twitch login of up to 25 letters, digits or underscores"}
		}
	case PlatformYouTube:
		switch {
		case youTubeIDPattern.MatchString(channel):
		case youTubeHandlePattern.MatchString(channel):
			channel = "@" + strings.TrimPrefix(channel, "@")
		default:
			return "", "", &ValidationError{Field: "channel", Problem: "must be a YouTube channel ID starting with UC, or an @handle"}
		}
	default:
		return "", "", &ValidationError{Field: "platform", Problem: "must be twitch or youtube"}
	}
	return channel, name, nil
}

func (s *Service) channelDetails(ctx context.Context, platform, channel, name string) (ChannelDetails, error) {
	if platform == PlatformYouTube {
		return s.youTubeDetails(ctx, channel, name)
	}

	if s.twitchUsers == nil {
		return ChannelDetails{}, ErrTwitchUnavailable
	}
	users, err := s.twitchUsers.Users(ctx, []string{channel})
	if err != nil {
		return ChannelDetails{}, fmt.Errorf("%w: look up %s: %w", ErrTwitchUnavailable, channel, err)
	}
	if len(users) == 0 {
		return ChannelDetails{}, ErrTwitchUserNotFound
	}
	user := users[0]
	return ChannelDetails{
		Platform:     platform,
		Channel:      user.Login,
		StreamerName: name,
		ChannelURL:   "https://twitch.tv/" + user.Login,
		TwitchUserID: &user.ID,
		AvatarURL:    &user.ProfileImageURL,
	}, nil
}

func (s *Service) youTubeDetails(ctx context.Context, channel, name string) (ChannelDetails, error) {
	lookup := s.youTube.ChannelByID
	if strings.HasPrefix(channel, "@") {
		lookup = s.youTube.ChannelByHandle
	}
	resolved, found, err := lookup(ctx, channel)
	if err != nil {
		return ChannelDetails{}, fmt.Errorf("%w: look up %s: %w", ErrYouTubeUnavailable, channel, err)
	}
	if !found {
		return ChannelDetails{}, ErrYouTubeNotFound
	}

	details := ChannelDetails{Platform: PlatformYouTube, Channel: resolved.ID, StreamerName: name, ChannelURL: "https://www.youtube.com/channel/" + resolved.ID}
	if resolved.AvatarURL != "" {
		details.AvatarURL = &resolved.AvatarURL
	}
	if resolved.Handle != "" {
		details.YouTubeHandle = &resolved.Handle
		details.ChannelURL = "https://www.youtube.com/" + resolved.Handle
	}
	return details, nil
}
