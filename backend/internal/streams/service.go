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

	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusDeclined = "declined"

	maxStreamerNameLength  = 100
	maxDeclineReasonLength = 500
)

var (
	ErrNotFound           = errors.New("stream not found")
	ErrChannelExists      = errors.New("that channel is already listed")
	ErrTwitchUserNotFound = errors.New("twitch does not know that channel")
	ErrTwitchUnavailable  = errors.New("twitch could not be reached, try again")
	ErrYouTubeNotFound    = errors.New("youtube does not know that channel")
	ErrYouTubeUnavailable = errors.New("youtube could not be reached, try again")
	ErrAlreadySubmitted   = errors.New("you already have a channel on that platform")
	ErrNotYours           = errors.New("that channel is not yours")
	ErrNotPending         = errors.New("that submission is no longer pending")
	ErrNotWithdrawable    = errors.New("approved channels can only be removed by an officer")
	ErrSubmitterBlocked   = errors.New("you cannot submit channels")
	ErrChannelBlocked     = errors.New("that channel cannot be submitted")
	ErrAlreadyBlocked     = errors.New("that is already blocked")
	ErrNoSubmitter        = errors.New("that channel has no submitter to block")
	ErrNoChannelID        = errors.New("that channel's Twitch ID is not known yet, try again after the next sync")
	ErrBlockNotFound      = errors.New("block not found")
	ErrNotVerifiable      = errors.New("that channel cannot be verified with Twitch")
	ErrTwitchMismatch     = errors.New("the Twitch account you signed in with does not own that channel")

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

// TwitchOwnership signs a member in on Twitch and returns the account they signed in
// as. A nil TwitchOwnership means Twitch verification is not configured.
type TwitchOwnership interface {
	AuthURL(state string) string
	Exchange(ctx context.Context, code string) (twitch.User, error)
}

type Service struct {
	repo        *Repo
	twitchUsers TwitchUsers
	youTube     YouTubeChannels
	ownership   TwitchOwnership
}

type ServiceOption func(*Service)

// WithTwitchOwnership enables approving a Twitch submission once its owner signs in
// on Twitch. Pass only a non-nil value: a typed nil would read as enabled.
func WithTwitchOwnership(ownership TwitchOwnership) ServiceOption {
	return func(s *Service) { s.ownership = ownership }
}

func NewService(repo *Repo, twitchUsers TwitchUsers, youTube YouTubeChannels, opts ...ServiceOption) *Service {
	s := &Service{repo: repo, twitchUsers: twitchUsers, youTube: youTube}
	for _, opt := range opts {
		opt(s)
	}
	return s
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

	channel, err := validateChannel(platform, channel)
	if err != nil {
		return "", "", err
	}
	return channel, name, nil
}

func validateChannel(platform, channel string) (string, error) {
	channel = strings.TrimSpace(channel)
	switch platform {
	case PlatformTwitch:
		channel = strings.ToLower(channel)
		if !twitchLoginPattern.MatchString(channel) {
			return "", &ValidationError{Field: "channel", Problem: "must be a Twitch login of up to 25 letters, digits or underscores"}
		}
	case PlatformYouTube:
		switch {
		case youTubeIDPattern.MatchString(channel):
		case youTubeHandlePattern.MatchString(channel):
			channel = "@" + strings.TrimPrefix(channel, "@")
		default:
			return "", &ValidationError{Field: "channel", Problem: "must be a YouTube channel ID starting with UC, or an @handle"}
		}
	default:
		return "", &ValidationError{Field: "platform", Problem: "must be twitch or youtube"}
	}
	return channel, nil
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
	for i := range owned {
		owned[i].CanVerify = s.ownership != nil && owned[i].Status == StatusPending && owned[i].Platform == PlatformTwitch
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

	blocked, err := s.repo.IsUserBlocked(ctx, userID)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("check submitter block: %w", err)
	}
	if blocked {
		return ManagedStream{}, ErrSubmitterBlocked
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
	channelBlocked, err := s.repo.IsChannelBlocked(ctx, details.Platform, blockKey(details))
	if err != nil {
		return ManagedStream{}, fmt.Errorf("check channel block: %w", err)
	}
	if channelBlocked {
		return ManagedStream{}, ErrChannelBlocked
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
	stream, err := s.repo.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("load stream %s: %w", id, err)
	}
	if stream.OwnerID == nil || *stream.OwnerID != userID {
		return ErrNotYours
	}
	if stream.Status == StatusApproved {
		return ErrNotWithdrawable
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("withdraw stream %s: %w", id, err)
	}
	return nil
}

func (s *Service) Resolve(ctx context.Context, id uuid.UUID, req ResolveRequest) (ManagedStream, error) {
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
	resolved, err := s.repo.SetStatus(ctx, id, req.Status, reason)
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

type BlockFromStreamRequest struct {
	Scope  string `json:"scope"`
	Reason string `json:"reason"`
}

type BlockChannelRequest struct {
	Platform string `json:"platform"`
	Channel  string `json:"channel"`
	Reason   string `json:"reason"`
}

const (
	scopeUser    = "user"
	scopeChannel = "channel"
)

// blockKey is the identifier a channel block matches on: the Twitch user ID, which
// survives a rename, or the YouTube channel ID.
func blockKey(d ChannelDetails) string {
	if d.Platform == PlatformYouTube {
		return d.Channel
	}
	return *d.TwitchUserID
}

func validateBlockReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxDeclineReasonLength {
		return "", &ValidationError{Field: "reason", Problem: fmt.Sprintf("must be at most %d characters", maxDeclineReasonLength)}
	}
	return reason, nil
}

func (s *Service) ListBlocks(ctx context.Context) ([]Block, error) {
	blocks, err := s.repo.ListBlocks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list blocks: %w", err)
	}
	return blocks, nil
}

// BlockFromStream blocks either the member who submitted the channel or the channel
// itself, and declines the pending submissions the block covers.
func (s *Service) BlockFromStream(ctx context.Context, officerID, id uuid.UUID, req BlockFromStreamRequest) (Block, error) {
	if req.Scope != scopeUser && req.Scope != scopeChannel {
		return Block{}, &ValidationError{Field: "scope", Problem: "must be user or channel"}
	}
	reason, err := validateBlockReason(req.Reason)
	if err != nil {
		return Block{}, err
	}

	target, err := s.repo.BlockTargetOf(ctx, id)
	if err != nil {
		return Block{}, fmt.Errorf("load block target %s: %w", id, err)
	}

	block := NewBlock{ID: uuid.New(), Reason: reason, CreatedBy: officerID}
	switch req.Scope {
	case scopeUser:
		if target.OwnerID == nil {
			return Block{}, ErrNoSubmitter
		}
		block.UserID = target.OwnerID
	case scopeChannel:
		if target.ChannelKey == "" {
			return Block{}, ErrNoChannelID
		}
		block.Platform, block.ChannelKey, block.ChannelLabel = &target.Platform, &target.ChannelKey, target.ChannelLabel
	}
	created, err := s.repo.AddBlock(ctx, block)
	if err != nil {
		return Block{}, fmt.Errorf("block %s of stream %s: %w", req.Scope, id, err)
	}
	return created, nil
}

// BlockChannel blocks a channel by name, whether or not anyone has listed or submitted it.
func (s *Service) BlockChannel(ctx context.Context, officerID uuid.UUID, req BlockChannelRequest) (Block, error) {
	channel, err := validateChannel(req.Platform, req.Channel)
	if err != nil {
		return Block{}, err
	}
	reason, err := validateBlockReason(req.Reason)
	if err != nil {
		return Block{}, err
	}

	details, err := s.channelDetails(ctx, req.Platform, channel, "")
	if err != nil {
		return Block{}, err
	}
	key, label := blockKey(details), details.Channel
	if details.YouTubeHandle != nil {
		label = *details.YouTubeHandle
	}
	created, err := s.repo.AddBlock(ctx, NewBlock{ID: uuid.New(), Platform: &details.Platform, ChannelKey: &key, ChannelLabel: label, Reason: reason, CreatedBy: officerID})
	if err != nil {
		return Block{}, fmt.Errorf("block %s channel %s: %w", req.Platform, channel, err)
	}
	return created, nil
}

func (s *Service) Unblock(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteBlock(ctx, id); err != nil {
		return fmt.Errorf("unblock %s: %w", id, err)
	}
	return nil
}

func (s *Service) VerificationEnabled() bool {
	return s.ownership != nil
}

// verifiableTwitchStream returns the member's own pending Twitch channel and the
// Twitch user ID it was stored with.
func (s *Service) verifiableTwitchStream(ctx context.Context, userID, id uuid.UUID) (BlockTarget, error) {
	stream, err := s.repo.Get(ctx, id)
	if err != nil {
		return BlockTarget{}, fmt.Errorf("load stream %s: %w", id, err)
	}
	switch {
	case stream.OwnerID == nil || *stream.OwnerID != userID:
		return BlockTarget{}, ErrNotYours
	case stream.Platform != PlatformTwitch:
		return BlockTarget{}, ErrNotVerifiable
	case stream.Status != StatusPending:
		return BlockTarget{}, ErrNotPending
	}
	target, err := s.repo.BlockTargetOf(ctx, id)
	if err != nil {
		return BlockTarget{}, fmt.Errorf("load twitch id of stream %s: %w", id, err)
	}
	if target.ChannelKey == "" {
		return BlockTarget{}, ErrNotVerifiable
	}
	return target, nil
}

// CheckVerifiable reports whether the member may verify the channel with Twitch.
func (s *Service) CheckVerifiable(ctx context.Context, userID, id uuid.UUID) error {
	if s.ownership == nil {
		return ErrNotVerifiable
	}
	_, err := s.verifiableTwitchStream(ctx, userID, id)
	return err
}

func (s *Service) TwitchVerificationURL(state string) string {
	return s.ownership.AuthURL(state)
}

// VerifyTwitch approves the member's pending channel when the Twitch account behind
// the code is the one the channel was stored with. Blocks still apply.
func (s *Service) VerifyTwitch(ctx context.Context, userID, id uuid.UUID, code string) (ManagedStream, error) {
	if s.ownership == nil {
		return ManagedStream{}, ErrNotVerifiable
	}
	target, err := s.verifiableTwitchStream(ctx, userID, id)
	if err != nil {
		return ManagedStream{}, err
	}

	userBlocked, err := s.repo.IsUserBlocked(ctx, userID)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("check submitter block: %w", err)
	}
	if userBlocked {
		return ManagedStream{}, ErrSubmitterBlocked
	}
	channelBlocked, err := s.repo.IsChannelBlocked(ctx, target.Platform, target.ChannelKey)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("check channel block: %w", err)
	}
	if channelBlocked {
		return ManagedStream{}, ErrChannelBlocked
	}

	account, err := s.ownership.Exchange(ctx, code)
	if err != nil {
		return ManagedStream{}, fmt.Errorf("%w: %w", ErrTwitchUnavailable, err)
	}
	if account.ID != target.ChannelKey {
		return ManagedStream{}, ErrTwitchMismatch
	}
	approved, err := s.repo.SetStatus(ctx, id, StatusApproved, "")
	if err != nil {
		return ManagedStream{}, fmt.Errorf("approve verified stream %s: %w", id, err)
	}
	return approved, nil
}
