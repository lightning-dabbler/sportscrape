//go:build unit

package wnba

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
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

type scheduleTransport string

func (body scheduleTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{Request: r, StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

// An unreadable date must fail the scrape, not return an empty success.
func TestMatchupUnreadableDates(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	const day, tipoff = "08/03/2026 00:00:00", "2026-08-04T01:00:00Z"
	for _, tc := range []struct{ name, day, tipoff, want string }{
		{"valid", day, tipoff, ""},
		{"tipoff", day, "invalid", "WNBA game 2"},
		{"schedule date", "invalid", tipoff, "WNBA schedule date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = scheduleTransport(fmt.Sprintf(`{"leagueSchedule":{"seasonYear":"2026","gameDates":[
				{"gameDate":%q,"games":[{"gameId":"1","gameDateTimeUTC":%q}]},
				{"gameDate":%q,"games":[{"gameId":"2","gameDateTimeUTC":%q}]}]}}`, day, tipoff, tc.day, tc.tipoff))
			s := NewMatchupScraper(WithMatchupDate("2026-08-03"))
			s.Init()
			defer s.Close()
			out := s.Scrape()
			if tc.want == "" {
				require.NoError(t, out.Error)
				require.Len(t, out.Output, 2)
				return
			}
			require.ErrorContains(t, out.Error, tc.want)
			require.EqualValues(t, 1, out.Context.Errors)
			require.Empty(t, out.Output)
		})
	}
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
