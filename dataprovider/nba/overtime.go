package nba

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/tidwall/gjson"
)

// A zero count means the caller omitted the status or used an unfamiliar label.
func finalPeriod(status string) int {
	switch status {
	case "Final":
		return 4
	case "Final/OT":
		return 5
	}
	if suffix, ok := strings.CutPrefix(status, "Final/OT"); ok {
		if n, err := strconv.ParseUint(suffix, 10, 16); err == nil && n > 0 {
			return 4 + int(n)
		}
	}
	return 0
}

var errSingleOvertime = errors.New("NBA game requires period=OT1")

// NBA only offers AllOT for games with multiple overtimes. A single-OT
// game silently returns full-game stats for AllOT. Keep the query local to
// this matchup because runners share one scraper across workers.
func (s *BaseEventDataScraper) fetchPeriodBoxScore(m model.Matchup, ctx *sportscrape.EventDataContext, feed sportscrape.Feed, dest any) (gameMinutes, error) {
	if s.Period != AllOT {
		page, err := s.URL(m.ShareURL)
		if err != nil {
			return gameMinutes{}, err
		}
		ctx.URL = page
		return s.fetchBoxScore(page, m.EventID, feed, dest)
	}
	expected := finalPeriod(m.EventStatusText)
	if expected == 4 {
		ctx.URL = m.ShareURL
		return gameMinutes{}, nil
	}
	for {
		period := AllOT.Period()
		if expected == 5 {
			period = "OT1"
		}
		page, err := s.urlForPeriod(m.ShareURL, period)
		if err != nil {
			return gameMinutes{}, err
		}
		ctx.URL = page
		minutes, err := s.fetchValidatedBoxScore(page, m.EventID, feed, func(props gjson.Result) error {
			return validateOvertime(props, m.EventID, s.BoxScoreType.Type(), expected)
		}, dest)
		if errors.Is(err, errSingleOvertime) {
			// The initial request discovered the period count. Start a fresh
			// retry budget for the correct URL, even with FetchAttempts=1.
			expected = 5
			continue
		}
		return minutes, err
	}
}

func validateOvertime(props gjson.Result, eventID, resource string, expected int) error {
	game := props.Get("game")
	status := game.Get("gameStatus")
	if expected == 0 && status.Type == gjson.Number && status.Int() != 3 {
		return nil
	}
	period := game.Get("period")
	if status.Type != gjson.Number || status.Int() != 3 || period.Type != gjson.Number ||
		period.Int() < 1 || (expected != 0 && period.Int() != int64(expected)) {
		return fmt.Errorf("%w: inconsistent overtime game status=%s period=%s (expected final period %d)", ErrBoxScoreStatsMissing, status, period, expected)
	}
	id := game.Get("gameId").Str
	if (eventID != "" && id != eventID) || (period.Int() > 4 && id == "") {
		return fmt.Errorf("%w: overtime game ID %q, expected %q", ErrBoxScoreStatsMissing, id, eventID)
	}
	if period.Int() <= 4 {
		return nil
	}
	if expected == 0 && period.Int() == 5 {
		return errSingleOvertime
	}

	// Both the cache key and its rangePeriod field contain serialized JSON.
	var key struct {
		GameID      string
		Resource    string
		RangePeriod string
	}
	var span struct {
		RangeType, StartPeriod, EndPeriod int64
	}
	raw := props.Get("boxscoreParams.initialBoxscoreCacheKey").Str
	if json.Unmarshal([]byte(raw), &key) != nil || json.Unmarshal([]byte(key.RangePeriod), &span) != nil {
		return fmt.Errorf("%w: missing or malformed overtime range metadata", ErrBoxScoreStatsMissing)
	}
	if key.GameID != id || key.Resource != resource || span.RangeType != 1 || span.StartPeriod != 5 || span.EndPeriod != period.Int() {
		return fmt.Errorf("%w: expected %s %s overtime periods 5-%d, got %s %s range type %d periods %d-%d",
			ErrBoxScoreStatsMissing, id, resource, period.Int(), key.GameID, key.Resource, span.RangeType, span.StartPeriod, span.EndPeriod)
	}
	return nil
}
