package nba

import (
	"encoding/json"
	"fmt"

	"github.com/tidwall/gjson"
)

// periodRange excludes elapsed time, which varies with game length.
type periodRange struct {
	rangeType, start, end int
}

// expectedRange maps the requested split to NBA.com's inclusive period bounds.
func expectedRange(period Period, final int) periodRange {
	switch period {
	case Q1:
		return periodRange{1, 1, 1}
	case Q2:
		return periodRange{1, 2, 2}
	case Q3:
		return periodRange{1, 3, 3}
	case Q4:
		return periodRange{1, 4, 4}
	case H1:
		return periodRange{1, 1, 2}
	case H2:
		return periodRange{1, 3, 4}
	case AllOT:
		return periodRange{1, 5, final}
	default:
		return periodRange{} // Full game, including feeds without a period query.
	}
}

// validateIdentity checks what NBA.com served. The echoed URL parameters can
// still describe the requested split when the page contains full-game totals.
func validateIdentity(props, game gjson.Result, eventID string, kind BoxScoreType, period Period) error {
	id := game.Get("gameId").Str
	if id == "" || (eventID != "" && id != eventID) {
		return fmt.Errorf("%w: game ID %q, expected %q", ErrBoxScoreStatsMissing, id, eventID)
	}
	raw := props.Get("boxscoreParams.initialBoxscoreCacheKey")
	if !raw.Exists() {
		return fmt.Errorf("%w: absent box score cache key", ErrBoxScoreStatsMissing)
	}
	// Treat an explicit null key with whStatus zero as authoritative.
	// Traditional rows share fields with other feeds, so player statistics
	// cannot establish which feed or period NBA.com served.
	if raw.Type == gjson.Null && numericZero(game.Get("whStatus")) {
		if kind == Traditional && period == Full {
			if eventID == "" {
				return fmt.Errorf("%w: cannot verify traditional fallback without an event ID", ErrBoxScoreStatsMissing)
			}
			return nil
		}
		return fmt.Errorf("%w: only traditional full-game statistics are available", ErrBoxScoreStatsUnavailable)
	}
	var key struct{ GameID, Resource, RangePeriod string }
	if err := json.Unmarshal([]byte(raw.Str), &key); err != nil || key.GameID != id || key.Resource != kind.Type() {
		return fmt.Errorf("%w: invalid cache key for %s %s", ErrBoxScoreStatsMissing, id, kind.Type())
	}
	// rangePeriod is itself serialized JSON. All three fields must be
	// present because zero is a valid value for each on full-game pages.
	var span struct{ RangeType, StartPeriod, EndPeriod *int }
	if err := json.Unmarshal([]byte(key.RangePeriod), &span); err != nil || span.RangeType == nil || span.StartPeriod == nil || span.EndPeriod == nil {
		return fmt.Errorf("%w: missing or malformed cache range", ErrBoxScoreStatsMissing)
	}
	if !kind.usesPeriod() {
		period = Full
	}
	want := expectedRange(period, int(game.Get("period").Int()))
	got := periodRange{*span.RangeType, *span.StartPeriod, *span.EndPeriod}
	if got != want {
		return fmt.Errorf("%w: expected %s range %+v, got %+v", ErrBoxScoreStatsMissing, period.Period(), want, got)
	}
	return nil
}
