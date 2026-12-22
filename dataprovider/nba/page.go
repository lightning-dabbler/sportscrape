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

func (s *BaseEventDataScraper) fetchBoxScoreForPeriod(page string, m model.Matchup, feed sportscrape.Feed, expected int, dest any) (gameMinutes, error) {
	minutes := gameMinutes{eventID: m.EventID, feed: feed}
	// Validate the game and its metadata together on each JSON or HTML attempt.
	err := s.fetchFeed(page, "game", func(props gjson.Result) error {
		if s.Period == AllOT {
			if err := validateOvertime(props, m.EventID, s.BoxScoreType.Type(), expected); err != nil {
				return err
			}
		}
		game := props.Get("game")
		// Feed selection reports missing or invalid objects.
		if !game.IsObject() {
			return nil
		}
		status := game.Get("gameStatus")
		if status.Type != gjson.Number {
			return fmt.Errorf("missing or invalid NBA game.gameStatus")
		}
		if s.BoxScoreType == Live {
			if status.Int() != 2 {
				return nil
			}
		} else if status.Int() != 3 {
			return nil
		}
		if s.Period == AllOT {
			period := game.Get("period")
			if period.Type != gjson.Number || period.Int() < 1 {
				return fmt.Errorf("missing or invalid NBA game.period")
			}
			if period.Int() <= 4 {
				return nil
			}
		}
		switch s.BoxScoreType {
		case Tracking, Hustle, Defense, Matchups:
			return validateCoverage(game, props, m, s.BoxScoreType, dest)
		default:
			return validateStats(game, s.BoxScoreType, "")
		}
	}, dest)
	if errors.Is(err, ErrBoxScoreStatsMissing) || errors.Is(err, ErrBoxScoreStatsUnavailable) {
		return minutes, fmt.Errorf("%s %s: %w", m.EventID, feed, err)
	}
	return minutes, err
}
