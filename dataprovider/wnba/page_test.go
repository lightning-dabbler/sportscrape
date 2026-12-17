//go:build unit

package wnba

import (
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestEventStats(t *testing.T) {
	check := validateStats("statistics")
	require.ErrorIs(t, check(gjson.Parse(`{"gameStatus":3,"homeTeam":{"players":[{"personId":1}]}}`)), ErrBoxScoreStatsMissing)
	require.NoError(t, check(gjson.Parse(`{"gameStatus":3,"awayTeam":{"players":[{"statistics":{}}]}}`)))
	require.NoError(t, check(gjson.Parse(`{"gameStatus":2}`)))
	require.Error(t, check(gjson.Parse(`{}`)))
}

func TestInvalidConfiguration(t *testing.T) {
	s := NewMatchupScraper(WithMatchupDate("2026-08-15"), WithMatchupEndDate("2026-08-14"))
	s.Init()
	defer s.Close()
	require.ErrorContains(t, s.Scrape().Error, "EndDate")
	box := NewBoxScoreAdvancedScraper()
	box.Init()
	require.Error(t, box.initErr)
	box.Timeout = time.Second
	box.Init()
	require.NoError(t, box.initErr)
	box.Close()
	box.Close()
}

func TestPeriodQueries(t *testing.T) {
	for period, want := range map[Period]string{Full: "All", Q1: "Q1", Q2: "Q2", Q3: "Q3", Q4: "Q4", H1: "1stHalf", H2: "2ndHalf", AllOT: "AllOT"} {
		s := BaseEventDataScraper{Period: period, FeedType: BoxScore, BoxScoreType: Advanced}
		raw, err := s.URL("https://www.wnba.com/game/dal-vs-ind-1022600254")
		require.NoError(t, err)
		endpoint, err := url.Parse(raw)
		require.NoError(t, err)
		require.Equal(t, want, endpoint.Query().Get("period"))
		require.Equal(t, "advanced", endpoint.Query().Get("type"))
		require.Equal(t, period != AllOT, s.PeriodBasedBoxScoreDataAvailable(4, 3))
		require.True(t, s.PeriodBasedBoxScoreDataAvailable(6, 3))
		require.False(t, s.PeriodBasedBoxScoreDataAvailable(4, 2))
	}
}
