package attunements

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/cageymage/fuzion/backend/internal/blizzard"
	"github.com/cageymage/fuzion/backend/internal/clock"
	"github.com/cageymage/fuzion/backend/internal/synclog"
)

const blizzardSyncSource = "blizzard-attunements"

type BlizzardQuests interface {
	CompletedQuests(ctx context.Context, characterSlug string) ([]int, error)
}

type SyncBlizzardAttunements struct {
	repo     *Repo
	blizzard BlizzardQuests
	syncLog  *synclog.Repo
	clock    clock.Clock
}

func NewSyncBlizzardAttunements(repo *Repo, client BlizzardQuests, syncLog *synclog.Repo, clk clock.Clock) *SyncBlizzardAttunements {
	return &SyncBlizzardAttunements{repo: repo, blizzard: client, syncLog: syncLog, clock: clk}
}

func (j *SyncBlizzardAttunements) Run(ctx context.Context) error {
	message, err := j.sync(ctx)
	if err != nil {
		if logErr := j.syncLog.Record(ctx, blizzardSyncSource, synclog.StatusError, err.Error()); logErr != nil {
			return errors.Join(err, logErr)
		}
		return err
	}
	return j.syncLog.Record(ctx, blizzardSyncSource, synclog.StatusOK, message)
}

func (j *SyncBlizzardAttunements) sync(ctx context.Context) (string, error) {
	characters, err := j.repo.syncableCharacters(ctx)
	if err != nil {
		return "", err
	}

	asked, found, notFound, failed := 0, 0, 0, 0
	var lastErr error
	for _, c := range characters {
		due := dueAttunements(c)
		if len(due) == 0 {
			continue
		}
		asked++
		slug := strings.ToLower(c.Name) + "-" + strings.ToLower(c.SecondaryName)
		ids, err := j.blizzard.CompletedQuests(ctx, slug)
		if errors.Is(err, blizzard.ErrNotFound) {
			slog.Warn("blizzard has no completed quests for character", "character", slug)
			notFound++
			continue
		}
		if err != nil {
			slog.Warn("could not read completed quests for character", "character", slug, "error", err)
			failed++
			lastErr = err
			continue
		}

		completed := make(map[int]bool, len(ids))
		for _, id := range ids {
			completed[id] = true
		}
		now := j.clock.Now()
		for _, a := range due {
			p, started := progressOf(a, completed)
			if !started {
				continue
			}
			if p.Attuned {
				found++
			}
			if err := j.repo.recordProgress(ctx, c.ID, a.Key, p, now); err != nil {
				return "", fmt.Errorf("store %s attunement of %s: %w", a.Key, slug, err)
			}
		}
	}
	// One character's failure is skipped, but every lookup failing points at the job itself,
	// such as rejected credentials.
	if asked > 0 && failed == asked {
		return "", fmt.Errorf("all %d quest lookups failed, the last with: %w", failed, lastErr)
	}
	return fmt.Sprintf("%d characters: %d attunements found, %d not found, %d quest lookups failed",
		asked, found, notFound, failed), nil
}

func dueAttunements(c syncableCharacter) []attunement {
	var due []attunement
	for _, a := range tracked {
		if c.Level >= a.MinLevel && !slices.Contains(c.Attuned, a.Key) {
			due = append(due, a)
		}
	}
	return due
}

// Characters imported before the roster sync read surnames still carry this secondary
// name, which gives no Blizzard slug to ask about.
const placeholderSecondaryName = "Unset"

type syncableCharacter struct {
	ID            uuid.UUID `db:"id"`
	Name          string    `db:"name"`
	SecondaryName string    `db:"secondary_name"`
	Level         int       `db:"level"`
	// Attuned holds the keys of the attunements already stored as complete.
	Attuned []string `db:"-"`
}

func lowestMinLevel() int {
	lowest := tracked[0].MinLevel
	for _, a := range tracked[1:] {
		lowest = min(lowest, a.MinLevel)
	}
	return lowest
}
