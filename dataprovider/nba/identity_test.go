//go:build unit

package nba

import (
	"fmt"
	"testing"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// testCacheKey reproduces NBA.com's serialized range inside a serialized key.
func testCacheKey(resource string, typ, start, end int) string {
	span := fmt.Sprintf(`{"rangeType":%d,"startPeriod":%d,"endPeriod":%d,"endRange":34800}`, typ, start, end)
	return fmt.Sprintf(`{"gameId":"test","resource":%q,"rangePeriod":%q}`, resource, span)
}

func TestBoxScoreIdentity(t *testing.T) {
	for _, tc := range []struct {
		kind                   BoxScoreType
		period                 Period
		final, typ, start, end int
	}{
		{Tracking, UndefinedPeriod, 4, 0, 0, 0}, {Hustle, UndefinedPeriod, 4, 0, 0, 0},
		{Defense, UndefinedPeriod, 4, 0, 0, 0}, {Matchups, UndefinedPeriod, 4, 0, 0, 0},
		{Traditional, Full, 6, 0, 0, 0}, {Traditional, Q1, 4, 1, 1, 1},
		{Advanced, Q2, 4, 1, 2, 2}, {Misc, Q3, 4, 1, 3, 3}, {Usage, Q4, 4, 1, 4, 4},
		{FourFactors, H1, 4, 1, 1, 2}, {Scoring, H2, 4, 1, 3, 4},
		{Traditional, AllOT, 5, 1, 5, 5}, {Advanced, AllOT, 7, 1, 5, 7},
	} {
		t.Run(fmt.Sprintf("%s/%s/%d", tc.kind.Type(), tc.period.Period(), tc.final), func(t *testing.T) {
			game := gjson.Parse(fmt.Sprintf(`{"gameId":"test","period":%d}`, tc.final))
			check := func(key string) error {
				props := gjson.Parse(fmt.Sprintf(`{"boxscoreParams":{"initialBoxscoreCacheKey":%q}}`, key))
				return validateIdentity(props, game, "test", tc.kind, tc.period)
			}
			resource := tc.kind.Type()
			require.NoError(t, check(testCacheKey(resource, tc.typ, tc.start, tc.end)))
			require.ErrorIs(t, check(testCacheKey("other", tc.typ, tc.start, tc.end)), ErrBoxScoreStatsMissing)
			require.ErrorIs(t, check(testCacheKey(resource, tc.typ, tc.start, tc.end+1)), ErrBoxScoreStatsMissing)
		})
	}
}

// TestCacheKeyRequirements ensures an invalid range cannot turn into a
// successful tracking skip, even when ptAvailable independently signals a gap.
func TestCacheKeyRequirements(t *testing.T) {
	s := BaseEventDataScraper{BoxScoreType: Tracking}
	for name, span := range map[string]string{
		"wrong type": "42", "missing fields": `"{}"`, "null": `"null"`, "invalid": `"bad"`,
		"missing start": fmt.Sprintf("%q", `{"rangeType":0,"endPeriod":0}`),
		"null end":      fmt.Sprintf("%q", `{"rangeType":0,"startPeriod":0,"endPeriod":null}`),
	} {
		t.Run(name, func(t *testing.T) {
			key := fmt.Sprintf(`{"gameId":"test","resource":"tracking","rangePeriod":%s}`, span)
			props := gjson.Parse(fmt.Sprintf(`{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":"test","gameStatus":3,"ptAvailable":0,"homeTeam":{"players":[]},"awayTeam":{"players":[]}}}`, key))
			var game map[string]any
			require.ErrorIs(t, s.validateBoxScore(props, model.Matchup{EventID: "test"}, 0, &game), ErrBoxScoreStatsMissing)
		})
	}
}

func TestTraditionalFallbackIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, params, flag string
		period             Period
		want               error
	}{
		{"full", `{"initialBoxscoreCacheKey":null}`, "0", Full, nil},
		{"quarter", `{"initialBoxscoreCacheKey":null}`, "0", Q1, ErrBoxScoreStatsUnavailable},
		{"overtime", `{"initialBoxscoreCacheKey":null}`, "0", AllOT, ErrBoxScoreStatsUnavailable},
		{"absent", "{}", "0", Q1, ErrBoxScoreStatsMissing},
		{"string null", `{"initialBoxscoreCacheKey":"null"}`, "0", Q1, ErrBoxScoreStatsMissing},
		{"wrong status", `{"initialBoxscoreCacheKey":null}`, "1", Full, ErrBoxScoreStatsMissing},
		{"string status", `{"initialBoxscoreCacheKey":null}`, `"0"`, Q1, ErrBoxScoreStatsMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			props := gjson.Parse(fmt.Sprintf(`{"boxscoreParams":%s,"game":{"gameId":"test","period":6,"whStatus":%s}}`, tc.params, tc.flag))
			game := props.Get("game")
			require.ErrorIs(t, validateIdentity(props, game, "test", Traditional, tc.period), tc.want)
			require.ErrorIs(t, validateIdentity(props, game, "wrong", Traditional, tc.period), ErrBoxScoreStatsMissing)
		})
	}
}
