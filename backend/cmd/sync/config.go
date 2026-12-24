package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type config struct {
	databaseURL string
	twitch      twitchConfig
	youTube     youTubeConfig
	blizzard    blizzardConfig
}

type twitchConfig struct {
	clientID     string
	clientSecret string
}

func (c twitchConfig) configured() bool {
	return c.clientID != "" && c.clientSecret != ""
}

type youTubeConfig struct {
	apiKey string
}

func (c youTubeConfig) configured() bool {
	return c.apiKey != ""
}

type blizzardConfig struct {
	enabled            bool
	professionsEnabled bool
	attunementsEnabled bool
	clientID         string
	clientSecret       string
	region             string
	namespace          string
	guildSlug          string
}

// The job is flagged off until Blizzard's API is known to serve Forever. Once it is
// switched on, a missing setting is a mistake worth failing loudly for.
func (c blizzardConfig) validate() error {
	required := []struct{ name, value string }{
		{"BLIZZARD_CLIENT_ID", c.clientID},
		{"BLIZZARD_CLIENT_SECRET", c.clientSecret},
		{"GUILD_NAME_SLUG", c.guildSlug},
	}
	var missing []string
	for _, r := range required {
		if r.value == "" {
			missing = append(missing, r.name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("SYNC_BLIZZARD_ROSTER_ENABLED is true but these are not set: %s", strings.Join(missing, ", "))
	}
	return nil
}

// validateCredentials is for the per-character jobs, which need no guild slug. flag names
// the switch that turned the job on.
func (c blizzardConfig) validateCredentials(flag string) error {
	var missing []string
	if c.clientID == "" {
		missing = append(missing, "BLIZZARD_CLIENT_ID")
	}
	if c.clientSecret == "" {
		missing = append(missing, "BLIZZARD_CLIENT_SECRET")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s is true but these are not set: %s", flag, strings.Join(missing, ", "))
	}
	return nil
}

func loadConfig() (config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return config{}, errors.New("DATABASE_URL is required")
	}

	region := envOr("BLIZZARD_REGION", "us")
	return config{
		databaseURL: databaseURL,
		twitch: twitchConfig{
			clientID:     os.Getenv("TWITCH_CLIENT_ID"),
			clientSecret: os.Getenv("TWITCH_CLIENT_SECRET"),
		},
		youTube: youTubeConfig{
			apiKey: os.Getenv("YOUTUBE_API_KEY"),
		},
		blizzard: blizzardConfig{
			enabled:            os.Getenv("SYNC_BLIZZARD_ROSTER_ENABLED") == "true",
			professionsEnabled: os.Getenv("SYNC_BLIZZARD_PROFESSIONS_ENABLED") == "true",
			attunementsEnabled: os.Getenv("SYNC_BLIZZARD_ATTUNEMENTS_ENABLED") == "true",
			clientID:           os.Getenv("BLIZZARD_CLIENT_ID"),
			clientSecret:       os.Getenv("BLIZZARD_CLIENT_SECRET"),
			region:             region,
			namespace:          envOr("BLIZZARD_NAMESPACE", "profile-forever-"+region),
			guildSlug:          os.Getenv("GUILD_NAME_SLUG"),
		},
	}, nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
