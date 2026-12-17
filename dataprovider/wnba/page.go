package wnba

import (
	"errors"
	"fmt"

	"github.com/lightning-dabbler/sportscrape/dataprovider/internal/nextjs"
	"github.com/tidwall/gjson"
)

var site = new(nextjs.Site)

func (s *Scraper) fetchFeed(page, key, statsKey string, dest any) error {
	if s.initErr != nil {
		return s.initErr
	}
	if s.client == nil {
		return errors.New("WNBA scraper is not initialized")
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
	}
	return client.Fetch(page, key, dest, validateStats(statsKey))
}

func validateStats(statsKey string) func(gjson.Result) error {
	if statsKey == "" {
		return nil
	}
	return func(data gjson.Result) error {
		status := data.Get("gameStatus")
		if status.Type != gjson.Number {
			return fmt.Errorf("missing or invalid WNBA game.gameStatus")
		}
		if status.Int() != 3 {
			return nil
		}
		// A final game may contain player identities with no statistics. Check for
		// key presence without decoding every player twice or rejecting DNPs.
		var players, stats bool
		for _, team := range []string{"homeTeam.players", "awayTeam.players"} {
			data.Get(team).ForEach(func(_, player gjson.Result) bool {
				players = true
				stats = player.Get(statsKey).Type == gjson.JSON
				return !stats
			})
			if stats {
				return nil
			}
		}
		if players {
			return fmt.Errorf("%w: no player %s", ErrBoxScoreStatsMissing, statsKey)
		}
		return nil
	}
}
