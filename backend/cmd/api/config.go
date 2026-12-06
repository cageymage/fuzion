package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type config struct {
	addr           string
	databaseURL    string
	allowedOrigins []string
	discord        discordConfig
	youtube        youTubeConfig
	twitch         twitchConfig
	battleNet      battleNetConfig

	// Optional: empty disables the Discord ping for new applications, so local
	// dev and CI need no real channel.
	recruitingWebhookURL string

	// Optional: empty disables the Discord cross-post when a news post is published.
	announcementsWebhookURL string

	// Optional: empty disables the Discord ping to officers for new rank change requests.
	rankRequestsWebhookURL string

	// Optional: empty disables the Turnstile bot check on new applications.
	turnstileSecretKey string

	// Public address of the site, used for links in announcements, e.g. http://localhost:5173 in dev.
	siteBaseURL string

	// Optional: empty disables the Raid-Helper webhook endpoint, so no event can be
	// mirrored without the key that proves a request came from Raid-Helper.
	raidHelperWebhookKey string

	submissions submissionsConfig
}

// SUBMISSIONS_ENABLED is the emergency switch for art submissions: false refuses
// uploads (officers can still review and delete), and unset means on, so a missing
// variable never silently closes the form. storageLimitBytes caps what all
// submissions may hold, so many accounts cannot fill the database.
type submissionsConfig struct {
	enabled           bool
	storageLimitBytes int64
}

const defaultSubmissionStorageMB = 512

func loadSubmissionsConfig() (submissionsConfig, error) {
	cfg := submissionsConfig{enabled: true, storageLimitBytes: defaultSubmissionStorageMB << 20}
	if raw := os.Getenv("SUBMISSIONS_ENABLED"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return submissionsConfig{}, fmt.Errorf("SUBMISSIONS_ENABLED must be true or false, got %q", raw)
		}
		cfg.enabled = enabled
	}
	if raw := os.Getenv("SUBMISSIONS_STORAGE_LIMIT_MB"); raw != "" {
		mb, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || mb < 1 {
			return submissionsConfig{}, fmt.Errorf("SUBMISSIONS_STORAGE_LIMIT_MB must be a whole number of MiB above 0, got %q", raw)
		}
		cfg.storageLimitBytes = mb << 20
	}
	return cfg, nil
}

// Optional: without both, officers cannot add or change Twitch channels, because
// each login is checked against Twitch when it is saved.
//
// TWITCH_REDIRECT_URL additionally lets members approve their own Twitch submission
// by signing in on Twitch; register it as the redirect URL of the Twitch application.
type twitchConfig struct {
	clientID     string
	clientSecret string
	redirectURL  string
}

func (c twitchConfig) configured() bool {
	return c.clientID != "" && c.clientSecret != ""
}

func (c twitchConfig) verificationEnabled() bool {
	return c.configured() && c.redirectURL != ""
}

// Both values are optional: without them the Home page simply has no suggested
// video to show, which local dev and forks should not have to set up.
type youTubeConfig struct {
	apiKey     string
	playlistID string
}

func (c youTubeConfig) enabled() bool {
	return c.apiKey != "" && c.playlistID != ""
}

// Optional: without BATTLENET_REDIRECT_URL, members cannot link a Battle.net
// account. The client credentials, region and namespace are the same ones the
// roster sync uses; region and namespace pick the game API that lists a member's
// characters.
type battleNetConfig struct {
	clientID     string
	clientSecret string
	redirectURL  string
	region       string
	namespace    string
}

func (c battleNetConfig) enabled() bool {
	return c.redirectURL != ""
}

type discordConfig struct {
	clientID     string
	clientSecret string
	redirectURL  string
	guildID      string
}

func loadConfig() (config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return config{}, errors.New("DATABASE_URL is required")
	}

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
		// Render injects PORT rather than letting the service pick its own.
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		}
	}

	allowedOrigins := []string{"http://localhost:5173"}
	if origins := os.Getenv("ALLOWED_ORIGINS"); origins != "" {
		allowedOrigins = strings.Split(origins, ",")
	}

	discord, err := loadDiscordConfig()
	if err != nil {
		return config{}, err
	}

	region := os.Getenv("BLIZZARD_REGION")
	if region == "" {
		region = "us"
	}
	namespace := os.Getenv("BLIZZARD_NAMESPACE")
	if namespace == "" {
		namespace = "profile-forever-" + region
	}
	battleNet := battleNetConfig{
		clientID:     os.Getenv("BLIZZARD_CLIENT_ID"),
		clientSecret: os.Getenv("BLIZZARD_CLIENT_SECRET"),
		redirectURL:  os.Getenv("BATTLENET_REDIRECT_URL"),
		region:       region,
		namespace:    namespace,
	}
	if battleNet.enabled() {
		for _, v := range []struct{ name, value string }{
			{"BLIZZARD_CLIENT_ID", battleNet.clientID},
			{"BLIZZARD_CLIENT_SECRET", battleNet.clientSecret},
		} {
			if v.value == "" {
				return config{}, fmt.Errorf("%s is required when BATTLENET_REDIRECT_URL is set", v.name)
			}
		}
	}

	submissions, err := loadSubmissionsConfig()
	if err != nil {
		return config{}, err
	}

	for _, webhook := range []string{"DISCORD_ANNOUNCEMENTS_WEBHOOK_URL", "DISCORD_RECRUITING_WEBHOOK_URL", "DISCORD_RANK_REQUESTS_WEBHOOK_URL"} {
		if os.Getenv(webhook) != "" && os.Getenv("SITE_BASE_URL") == "" {
			return config{}, fmt.Errorf("SITE_BASE_URL is required when %s is set", webhook)
		}
	}

	return config{
		addr:           addr,
		databaseURL:    databaseURL,
		allowedOrigins: allowedOrigins,
		discord:        discord,
		battleNet:      battleNet,
		twitch: twitchConfig{
			clientID:     os.Getenv("TWITCH_CLIENT_ID"),
			clientSecret: os.Getenv("TWITCH_CLIENT_SECRET"),
			redirectURL:  os.Getenv("TWITCH_REDIRECT_URL"),
		},
		youtube: youTubeConfig{
			apiKey:     os.Getenv("YOUTUBE_API_KEY"),
			playlistID: os.Getenv("YOUTUBE_PLAYLIST_ID"),
		},
		recruitingWebhookURL:    os.Getenv("DISCORD_RECRUITING_WEBHOOK_URL"),
		announcementsWebhookURL: os.Getenv("DISCORD_ANNOUNCEMENTS_WEBHOOK_URL"),
		rankRequestsWebhookURL:  os.Getenv("DISCORD_RANK_REQUESTS_WEBHOOK_URL"),
		turnstileSecretKey:      os.Getenv("TURNSTILE_SECRET_KEY"),
		siteBaseURL:             os.Getenv("SITE_BASE_URL"),
		raidHelperWebhookKey:    os.Getenv("RAID_HELPER_WEBHOOK_SECRET"),
		submissions:             submissions,
	}, nil
}

// A mis-deployed API should refuse to start rather than 500 on every login attempt.
func loadDiscordConfig() (discordConfig, error) {
	cfg := discordConfig{
		clientID:     os.Getenv("DISCORD_CLIENT_ID"),
		clientSecret: os.Getenv("DISCORD_CLIENT_SECRET"),
		redirectURL:  os.Getenv("DISCORD_REDIRECT_URL"),
		guildID:      os.Getenv("DISCORD_GUILD_ID"),
	}
	for _, v := range []struct{ name, value string }{
		{"DISCORD_CLIENT_ID", cfg.clientID},
		{"DISCORD_CLIENT_SECRET", cfg.clientSecret},
		{"DISCORD_REDIRECT_URL", cfg.redirectURL},
	} {
		if v.value == "" {
			return discordConfig{}, fmt.Errorf("%s is required", v.name)
		}
	}
	return cfg, nil
}
