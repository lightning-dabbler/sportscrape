package nba

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/internal/nextjs"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/tidwall/gjson"
)

var site = new(nextjs.Site)

func (s *Scraper) fetchFeed(page, key string, validateProps func(gjson.Result) error, dest any) error {
	if s.initErr != nil {
		return s.initErr
	}
	if s.client == nil {
		return errors.New("NBA scraper is not initialized")
	}
	attempts := s.FetchAttempts
	if attempts <= 0 {
		attempts = DefaultFetchAttempts
	}
	client := nextjs.Client{
		HTTP:              s.client,
		Site:              site,
		NetworkHeaders:    s.NetworkHeaders,
		Debug:             s.Debug,
		FetchAttempts:     attempts,
		FetchRetryBackoff: s.FetchRetryBackoff,
		Retryable:         ErrBoxScoreStatsMissing,
		RetryWithHTML:     key == "game",
		ValidatePageProps: validateProps,
	}
	if key == "game" {
		client.RetryBackoff = boxScoreBackoff
	}
	return client.Fetch(page, key, dest, nil)
}

// boxScoreBackoff doubles the delay after each failed attempt and adds
// ±20% jitter. Stop doubling once even the shortest delay reaches the cap.
func boxScoreBackoff(base time.Duration, attempt int) time.Duration {
	const limit = time.Minute
	if base <= 0 {
		return 0
	}
	for i := 1; i < attempt && base < limit*5/4; i++ {
		base *= 2
	}
	if base >= limit*5/4 {
		return limit
	}
	spread := base / 5
	return min(limit, base-spread+rand.N(2*spread+1))
}

// fetchBoxScore loads one game and returns a minutes parser for that game and feed.
func (s *BaseEventDataScraper) fetchBoxScore(page string, m model.Matchup, feed sportscrape.Feed, dest any) (gameMinutes, error) {
	return s.fetchBoxScoreForPeriod(page, m, feed, 0, dest)
}

// fetchBoxScoreForPeriod validates each response independently, including HTML retries.
func (s *BaseEventDataScraper) fetchBoxScoreForPeriod(page string, m model.Matchup, feed sportscrape.Feed, expected int, dest any) (gameMinutes, error) {
	minutes := gameMinutes{eventID: m.EventID, feed: feed}
	err := s.fetchFeed(page, "game", func(props gjson.Result) error {
		err := s.validateBoxScore(props, m, expected)
		if errors.Is(err, ErrBoxScoreStatsUnavailable) {
			return verifyCoverageGap(props, m.EventID, dest, err)
		}
		return err
	}, dest)
	if errors.Is(err, ErrBoxScoreStatsMissing) || errors.Is(err, ErrBoxScoreStatsUnavailable) {
		return minutes, fmt.Errorf("%s %s: %w", m.EventID, feed, err)
	}
	return minutes, err
}

// validateBoxScore checks eligibility before interpreting coverage or range metadata.
func (s *BaseEventDataScraper) validateBoxScore(props gjson.Result, m model.Matchup, expected int) error {
	game := props.Get("game")
	if s.Period == AllOT {
		if err := validateOvertimeGame(game, m.EventID, expected); err != nil {
			return err
		}
		if game.Get("period").Int() <= 4 {
			return nil
		}
	}
	// Feed selection reports missing or invalid objects.
	if !game.IsObject() {
		return nil
	}
	status := game.Get("gameStatus")
	if status.Type != gjson.Number {
		return errors.New("missing or invalid NBA game.gameStatus")
	}
	if s.BoxScoreType == Live {
		if status.Int() != 2 {
			return nil
		}
		return validateAvailability(game, Live, "")
	}
	if status.Int() != 3 {
		return nil
	}
	if err := validateIdentity(props, game, m.EventID, s.BoxScoreType, s.Period); err != nil {
		if s.Period == AllOT {
			return fmt.Errorf("overtime: %w", err)
		}
		return err
	}
	return validateAvailability(game, s.BoxScoreType, m.SeasonYear)
}
