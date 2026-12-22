//go:build unit

package nba

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
)

// TestReportedTraditionalOnlyGames replays trimmed __NEXT_DATA__ pageProps.
// Each capture retains the first player per side and shared defense statistics.
func TestReportedTraditionalOnlyGames(t *testing.T) {
	for _, tc := range []struct {
		id    string
		kind  BoxScoreType
		props string
	}{
		{"1522600004", Defense, `{
 "boxscoreParams":{"defaultRangeString":null,"initialBoxscoreCacheKey":null},
 "initialQueryParams":{"type":"defense","props":["gsw-vs-dal-1522600004","box-score"]},
 "game":{"gameId":"1522600004","gameStatus":3,"period":4,"whStatus":0,"ptAvailable":0,
  "homeTeam":{"players":[{"personId":1643547,"statistics":{"points":9,"fieldGoalsAttempted":14,"reboundsTotal":6,"steals":1,"blocks":1}}]},
  "awayTeam":{"players":[{"personId":1642865,"statistics":{"points":21,"fieldGoalsAttempted":13,"reboundsTotal":10,"steals":0,"blocks":0}}]}}}
`},
		{"0012600033", Defense, `{
 "boxscoreParams":{"defaultRangeString":null,"initialBoxscoreCacheKey":null},
 "initialQueryParams":{"type":"defense","props":["gsw-vs-por-0012600033","box-score"]},
 "game":{"gameId":"0012600033","gameStatus":3,"period":4,"whStatus":0,"ptAvailable":0,
  "homeTeam":{"players":[{"personId":1630166,"statistics":{"points":23,"fieldGoalsAttempted":13,"reboundsTotal":2,"steals":0,"blocks":0}}]},
  "awayTeam":{"players":[{"personId":1631207,"statistics":{"points":23,"fieldGoalsAttempted":18,"reboundsTotal":8,"steals":4,"blocks":0}}]}}}
`},
		{"0012300003", Usage, `{
 "boxscoreParams":{"defaultRangeString":null,"initialBoxscoreCacheKey":null},
 "initialQueryParams":{"period":"All","type":"usage","props":["lal-vs-gsw-0012300003","box-score"]},
 "game":{"gameId":"0012300003","gameStatus":3,"period":4,"whStatus":0,"ptAvailable":0,
  "homeTeam":{"players":[{"personId":203952,"statistics":{"points":6,"fieldGoalsAttempted":6,"reboundsTotal":3,"steals":0,"blocks":0}}]},
  "awayTeam":{"players":[{"personId":1629020,"statistics":{"points":6,"fieldGoalsAttempted":4,"reboundsTotal":7,"steals":1,"blocks":0}}]}}}
`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			isolatedSite(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				fmt.Fprint(w, overtimeHTML(tc.props))
			}))
			defer server.Close()
			m := model.Matchup{EventID: tc.id, ShareURL: server.URL}
			switch tc.kind {
			case Usage:
				s := NewBoxScoreUsageScraper(WithBoxScoreUsageTimeout(time.Second), WithBoxScoreUsagePeriod(Full))
				s.Init()
				defer s.Close()
				out := s.Scrape(m)
				require.ErrorIs(t, out.Error, ErrBoxScoreStatsUnavailable)
				require.Empty(t, out.Output)
			case Defense:
				s := NewBoxScoreDefenseScraper(WithBoxScoreDefenseTimeout(time.Second))
				s.Init()
				defer s.Close()
				out := s.Scrape(m)
				require.ErrorIs(t, out.Error, ErrBoxScoreStatsUnavailable)
				require.Empty(t, out.Output)
			default:
				t.Fatalf("unsupported fixture feed %v", tc.kind)
			}
			require.EqualValues(t, 1, calls.Load())
		})
	}
}
