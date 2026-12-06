package streams

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/cageymage/fuzion/backend/internal/clock"
	"github.com/cageymage/fuzion/backend/internal/twitch"
	"github.com/cageymage/fuzion/backend/internal/youtube"
)

const (
	PlatformTwitch  = "twitch"
	PlatformYouTube = "youtube"

	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusDeclined = "declined"

	maxStreamerNameLength  = 100
	maxDeclineReasonLength = 500
)

var (
	ErrNotFound           = errors.New("stream not found")
	ErrChannelExists      = errors.New("that channel is already listed or waiting for review")
	ErrTwitchUserNotFound = errors.New("twitch does not know that channel")
	ErrTwitchUnavailable  = errors.New("twitch could not be reached, try again")
	ErrYouTubeNotFound    = errors.New("youtube does not know that channel")
	ErrYouTubeUnavailable = errors.New("youtube could not be reached, try again")
	ErrAlreadySubmitted   = errors.New("you already have a channel on that platform")
	ErrNotYours           = errors.New("that channel is not yours")
	ErrNotPending         = errors.New("that submission is no longer pending")
	ErrNotWithdrawable    = errors.New("approved channels can only be removed by an officer")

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
	clock       clock.Clock
	twitchUsers TwitchUsers
	youTube     YouTubeChannels
}

func NewService(repo *Repo, clock clock.Clock, twitchUsers TwitchUsers, youTube YouTubeChannels) *Service {
	return &Service{repo: repo, clock: clock, twitchUsers: twitchUsers, youTube: youTube}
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
	created, err := s.repo.Insert(ctx, uuid.New(), details, nil, StatusApproved)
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
	updated, err := s.repo.Replace(ctx, id, details, nil)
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

type ResolveRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (s *Service) ListMine(ctx context.Context, userID uuid.UUID) ([]ManagedStream, error) {
	owned, err := s.repo.ListOwnedBy(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("my streams: %w", err)
	}
	return owned, nil
}

// Submit files a pending channel for the member. A declined submission on the same
// platform is replaced rather than left behind, so a member always has at most one
// row per platform.
func (s *Service) Submit(ctx context.Context, userID uuid.UUID, req SaveRequest) (ManagedStream, error) {
	channel, name, err := validate(req.Platform, req.Channel, req.StreamerName)
	if err != nil {
		return ManagedStream{}, err
	}

	owned, err := s.repo.ListOwnedBy(ctx, userID)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("load my streams: %w", err)
	}
	var declined *ManagedStream
	for i, existing := range owned {
		if existing.Platform != req.Platform {
			continue
		}
		if existing.Status != StatusDeclined {
			return ManagedStream{}, ErrAlreadySubmitted
		}
		declined = &owned[i]
	}

	details, err := s.channelDetails(ctx, req.Platform, channel, name)
	if err != nil {
		return ManagedStream{}, err
	}
	pending := StatusPending
	if declined != nil {
		submitted, err := s.repo.Replace(ctx, declined.ID, details, &pending)
		if err != nil {
			return ManagedStream{}, fmt.Errorf("resubmit %s channel %s: %w", req.Platform, details.Channel, err)
		}
		return submitted, nil
	}
	submitted, err := s.repo.Insert(ctx, uuid.New(), details, &userID, StatusPending)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("submit %s channel %s: %w", req.Platform, details.Channel, err)
	}
	return submitted, nil
}

// Withdraw lets a member take back a submission that is still pending or was declined;
// once a channel is approved only an officer can remove it.
func (s *Service) Withdraw(ctx context.Context, userID, id uuid.UUID) error {
	deleted, err := s.repo.DeleteUnapprovedOwnedBy(ctx, id, userID)
	if err != nil {
		return fmt.Errorf("withdraw stream %s: %w", id, err)
	}
	if deleted {
		return nil
	}
	stream, err := s.repo.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("load stream %s: %w", id, err)
	}
	if stream.OwnerID == nil || *stream.OwnerID != userID {
		return ErrNotYours
	}
	return ErrNotWithdrawable
}

func (s *Service) Resolve(ctx context.Context, id uuid.UUID, reviewer uuid.UUID, req ResolveRequest) (ManagedStream, error) {
	reason := strings.TrimSpace(req.Reason)
	switch {
	case req.Status != StatusApproved && req.Status != StatusDeclined:
		return ManagedStream{}, &ValidationError{Field: "status", Problem: "must be approved or declined"}
	case utf8.RuneCountInString(reason) > maxDeclineReasonLength:
		return ManagedStream{}, &ValidationError{Field: "reason", Problem: fmt.Sprintf("must be at most %d characters", maxDeclineReasonLength)}
	}
	if req.Status == StatusApproved {
		reason = ""
	}

	stream, err := s.repo.Get(ctx, id)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("load stream %s: %w", id, err)
	}
	if stream.Status != StatusPending {
		return ManagedStream{}, ErrNotPending
	}
	resolved, err := s.repo.SetStatus(ctx, id, req.Status, reason, reviewer, s.clock.Now())
	if err != nil {
		return ManagedStream{}, fmt.Errorf("resolve stream %s: %w", id, err)
	}
	return resolved, nil
}

func (s *Service) CountPending(ctx context.Context) (int, error) {
	n, err := s.repo.CountPending(ctx)
	if err != nil {
		return 0, fmt.Errorf("count pending streams: %w", err)
	}
	return n, nil
}
