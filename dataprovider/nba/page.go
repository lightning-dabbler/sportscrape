package nba

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/internal/nextjs"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/jsonresponse"
	"github.com/tidwall/gjson"
)

var site = new(nextjs.Site)

// fetchFeed validates a Next.js feed before decoding it into dest.
func (s *Scraper) fetchFeed(page, key string, validate func(gjson.Result) error, dest any) error {
	return s.fetchPage(page, key, validate, nil, dest)
}

func (s *Scraper) fetchPage(page, key string, validate, validateProps func(gjson.Result) error, dest any) error {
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
		RetryWithHTML:     validate != nil,
		ValidatePageProps: validateProps,
	}
	if key == "game" {
		client.RetryBackoff = boxScoreBackoff
	}
	return client.Fetch(page, key, dest, validate)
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
func (s *BaseEventDataScraper) fetchBoxScore(page, eventID string, feed sportscrape.Feed, dest any) (gameMinutes, error) {
	return s.fetchValidatedBoxScore(page, eventID, feed, nil, dest)
}

func (s *BaseEventDataScraper) fetchValidatedBoxScore(page, eventID string, feed sportscrape.Feed, validateProps func(gjson.Result) error, dest any) (gameMinutes, error) {
	minutes := gameMinutes{eventID: eventID, feed: feed}
	err := s.fetchPage(page, "game", func(game gjson.Result) error {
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
		return validateStats(game, s.BoxScoreType)
	}, validateProps, dest)
	if errors.Is(err, ErrBoxScoreStatsMissing) {
		return minutes, fmt.Errorf("%s %s: %w", eventID, feed, err)
	}
	return minutes, err
}

// validateStats requires stats from both teams while allowing individual players to sit out.
func validateStats(game gjson.Result, kind BoxScoreType) error {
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
			available, err = playerHasStats(player, kind)
			found = found || available
			return err == nil
		})
		if err != nil {
			return fmt.Errorf("invalid NBA %s player statistics: %w", team, err)
		}
		if !found {
			missing = append(missing, team)
		}
	}
	if len(missing) > 0 {
		if !gjson.Valid(game.Raw) {
			return errors.New("malformed NBA game JSON")
		}
		return fmt.Errorf("%w: no requested statistics for %s", ErrBoxScoreStatsMissing, strings.Join(missing, ", "))
	}
	return nil
}

// playerHasStats checks direct player statistics or statistics nested under matchups.
func playerHasStats(player gjson.Result, kind BoxScoreType) (bool, error) {
	if !player.IsObject() {
		return false, errors.New("expected player object")
	}
	if kind != Matchups {
		return hasValues(player.Get("statistics"), kind)
	}
	stats := player.Get("matchups")
	if stats.Type == gjson.Null {
		return false, nil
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
		available, err = hasValues(pair.Get("statistics"), kind)
		found = found || available
		return err == nil
	})
	return found, err
}

// hasValues reports whether any statistic is set. Numeric zero counts as a value.
func hasValues(stats gjson.Result, kind BoxScoreType) (bool, error) {
	if stats.Type == gjson.Null {
		return false, nil
	}
	if !stats.IsObject() {
		return false, errors.New("expected statistics object")
	}
	found := false
	stats.ForEach(func(key, value gjson.Result) bool {
		found = statFields[kind][key.Str] && value.Type != gjson.Null && (value.Type != gjson.String || value.Str != "")
		return !found
	})
	return found, nil
}

// Use the same JSON fields as the decoder. A new statistic in a response
// model is automatically eligible without a separate list of example fields.
var statFields = map[BoxScoreType]map[string]bool{
	Traditional: playerStatFields(jsonresponse.BoxScoreTraditionalStats{}.Players),
	Advanced:    playerStatFields(jsonresponse.BoxScoreAdvancedStats{}.Players),
	Misc:        playerStatFields(jsonresponse.BoxScoreMiscStats{}.Players),
	Scoring:     playerStatFields(jsonresponse.BoxScoreScoringStats{}.Players),
	Usage:       playerStatFields(jsonresponse.BoxScoreUsageStats{}.Players),
	FourFactors: playerStatFields(jsonresponse.BoxScoreFourFactorsStats{}.Players),
	Tracking:    playerStatFields(jsonresponse.BoxScoreTrackingStats{}.Players),
	Hustle:      playerStatFields(jsonresponse.BoxScoreHustleStats{}.Players),
	Defense:     playerStatFields(jsonresponse.BoxScoreDefenseStats{}.Players),
	Matchups:    playerStatFields(jsonresponse.BoxScoreMatchupsStats{}.Players),
	Live:        playerStatFields(jsonresponse.BoxScoreLiveStats{}.Players),
}

func playerStatFields[T any](_ []T) map[string]bool {
	player := reflect.TypeFor[T]()
	if pairs, ok := player.FieldByName("Matchups"); ok {
		player = pairs.Type.Elem()
	}
	stats, ok := player.FieldByName("Statistics")
	if !ok {
		return nil
	}
	fields := make(map[string]bool, stats.Type.NumField())
	for i := range stats.Type.NumField() {
		name, _, _ := strings.Cut(stats.Type.Field(i).Tag.Get("json"), ",")
		// Playing time alone is shared across box scores.
		if name != "" && name != "-" && name != "minutes" && name != "minutesCalculated" {
			fields[name] = true
		}
	}
	return fields
}
