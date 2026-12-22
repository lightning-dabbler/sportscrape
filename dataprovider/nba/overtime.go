package nba

import (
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

// query returns the period requested for this game, including the single-OT exception.
func (p Period) query(expected int) string {
	if p == AllOT && expected == 5 {
		return "OT1"
	}
	return p.Period()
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
		return s.fetchBoxScore(page, m, feed, dest)
	}
	expected := finalPeriod(m.EventStatusText)
	if expected == 4 {
		ctx.URL = m.ShareURL
		return gameMinutes{}, nil
	}
	for {
		page, err := s.urlForPeriod(m.ShareURL, s.Period.query(expected))
		if err != nil {
			return gameMinutes{}, err
		}
		ctx.URL = page
		minutes, err := s.fetchBoxScoreForPeriod(page, m, feed, expected, dest)
		if errors.Is(err, errSingleOvertime) {
			// The initial request discovered the period count. Start a fresh
			// retry budget for the correct URL, even with FetchAttempts=1.
			expected = 5
			continue
		}
		return minutes, err
	}
}

// validateOvertimeGame verifies the final period before choosing the overtime query.
func validateOvertimeGame(game gjson.Result, eventID string, expected int) error {
	status := game.Get("gameStatus")
	if expected == 0 && status.Type == gjson.Number && status.Int() != 3 {
		return nil
	}
	period := game.Get("period")
	if status.Type != gjson.Number || status.Int() != 3 || period.Type != gjson.Number ||
		period.Int() < 1 || (expected != 0 && period.Int() != int64(expected)) {
		return fmt.Errorf("%w: inconsistent overtime game status=%s period=%s (expected final period %d)", ErrBoxScoreStatsMissing, status, period, expected)
	}
	// Discovery can finish without reaching cache validation. Never infer
	// regulation or switch to OT1 from another game's period count.
	if expected == 0 && period.Int() <= 5 {
		id := game.Get("gameId").Str
		if (eventID != "" && id != eventID) || (period.Int() == 5 && id == "") {
			return fmt.Errorf("%w: overtime discovery game ID %q, expected %q", ErrBoxScoreStatsMissing, id, eventID)
		}
		if period.Int() == 5 {
			return errSingleOvertime
		}
	}
	return nil
}
