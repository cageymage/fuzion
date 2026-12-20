package raidhelper

import (
	"context"
	"errors"
	"time"
)

var ErrInvalidEvent = errors.New("raid-helper event has no id or start time")

// Event holds the webhook body fields the Calendar mirror uses. The body is the full
// Raid-Helper event object; see plans/integrations/raid-helper.md.
type Event struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	StartTime   int64  `json:"startTime"`
	LastUpdated int64  `json:"lastUpdated"`
	ChannelID   string `json:"channelId"`
	ChannelName string `json:"channelName"`
}

type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

func (s *Service) Save(ctx context.Context, event Event) error {
	raid, err := toRaid(event)
	if err != nil {
		return err
	}
	return s.repo.Upsert(ctx, raid)
}

func (s *Service) Delete(ctx context.Context, event Event) error {
	raid, err := toRaid(event)
	if err != nil {
		return err
	}
	return s.repo.MarkDeleted(ctx, raid)
}

func toRaid(event Event) (mirroredRaid, error) {
	if event.ID == "" || event.StartTime <= 0 {
		return mirroredRaid{}, ErrInvalidEvent
	}
	return mirroredRaid{
		EventID:     event.ID,
		Title:       event.Title,
		StartsAt:    time.Unix(event.StartTime, 0).UTC(),
		LastUpdated: event.LastUpdated,
	}, nil
}
