package nba

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/internal/nextjs"
	"github.com/tidwall/gjson"
)

var site = new(nextjs.Site)

// fetchFeed validates a Next.js feed before decoding it into dest.
func (s *Scraper) fetchFeed(page, key string, validate func(gjson.Result) error, dest any) error {
	return s.fetch(page, key, validate, dest, false)
}

func (s *Scraper) fetch(page, key string, validate func(gjson.Result) error, dest any, retryMissing bool) error {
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
		RetryMissingFeed:  retryMissing,
		RetryWithHTML:     validate != nil,
	}
	return client.Fetch(page, key, dest, validate)
}

// fetchBoxScore loads one game and returns a minutes parser for that game and feed.
func (s *BaseEventDataScraper) fetchBoxScore(page, eventID string, feed sportscrape.Feed, key string, dest any) (gameMinutes, error) {
	minutes := gameMinutes{eventID: eventID, feed: feed}
	historical := s.BoxScoreType != Live
	err := s.fetch(page, "game", func(game gjson.Result) error {
		status := game.Get("gameStatus")
		if status.Type != gjson.Number {
			return fmt.Errorf("missing or invalid NBA game.gameStatus")
		}
		if status.Int() != 3 || s.BoxScoreType == Live {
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
		return validateStats(game, key)
	}, dest, historical)
	if historical && errors.Is(err, nextjs.ErrFeedMissing) {
		// The untouched game's zero status yields no rows in every historical scraper.
		log.Printf("Warning: NBA game unavailable event_id=%q feed=%q period=%q url=%q error=%q", eventID, feed, s.Period.Period(), page, err)
		return minutes, nil
	}
	return minutes, err
}

// validateStats requires stats from both teams while allowing individual players to sit out.
func validateStats(game gjson.Result, key string) error {
	var missing []string
	for _, team := range []string{"homeTeam", "awayTeam"} {
		players := game.Get(team + ".players")
		if !players.IsArray() {
			return fmt.Errorf("missing or invalid NBA %s.players", team)
		}
		var found bool
		var err error
		players.ForEach(func(_, player gjson.Result) bool {
			var available bool
			available, err = playerHasStats(player, key)
			found = found || available
			return err == nil
		})
		if err != nil {
			return fmt.Errorf("invalid NBA %s player %s: %w", team, key, err)
		}
		if !found {
			missing = append(missing, team)
		}
	}
	if len(missing) > 0 {
		if !gjson.Valid(game.Raw) {
			return errors.New("malformed NBA game JSON")
		}
		return fmt.Errorf("%w: no player %s for %s", ErrBoxScoreStatsMissing, key, strings.Join(missing, ", "))
	}
	return nil
}

// playerHasStats checks direct player statistics or statistics nested under matchups.
func playerHasStats(player gjson.Result, key string) (bool, error) {
	if !player.IsObject() {
		return false, errors.New("expected player object")
	}
	stats := player.Get(key)
	if key != "matchups" || stats.Type == gjson.Null {
		return hasValues(stats)
	}
	if !stats.IsArray() {
		return false, errors.New("expected matchup array")
	}
	var found bool
	var err error
	stats.ForEach(func(_, pair gjson.Result) bool {
		if !pair.IsObject() {
			err = errors.New("expected matchup object")
			return false
		}
		var available bool
		available, err = hasValues(pair.Get("statistics"))
		found = found || available
		return err == nil
	})
	return found, err
}

// hasValues reports whether any statistic is set. Numeric zero counts as a value.
func hasValues(stats gjson.Result) (bool, error) {
	if stats.Type == gjson.Null {
		return false, nil
	}
	if !stats.IsObject() {
		return false, errors.New("expected statistics object")
	}
	found := false
	stats.ForEach(func(_, value gjson.Result) bool {
		found = value.Type != gjson.Null && (value.Type != gjson.String || value.Str != "")
		return !found
	})
	return found, nil
}
