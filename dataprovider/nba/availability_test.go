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

func boxScorePage(status int, home, away string) string {
	return fmt.Sprintf(`<script id="__NEXT_DATA__">{"props":{"pageProps":{"game":{"gameId":"test","gameStatus":%d,"period":4,"homeTeam":{"players":[%s]},"awayTeam":{"players":[%s]}}}}}</script>`, status, home, away)
}

func TestBoxScoreAvailability(t *testing.T) {
	isolatedSite(t)
	for _, tc := range []struct {
		kind  BoxScoreType
		field string
	}{
		{Traditional, "assists"}, {Advanced, "trueShootingPercentage"}, {Misc, "pointsPaint"},
		{Scoring, "percentagePoints2pt"}, {Usage, "usagePercentage"}, {FourFactors, "teamTurnoverPercentage"},
		{Tracking, "speed"}, {Hustle, "deflections"}, {Defense, "partialPossessions"},
		{Matchups, "matchupFieldGoalsAttempted"}, {Live, "points"},
	} {
		name := tc.kind.Type()
		if tc.kind == Live {
			name = "live"
		}
		t.Run(name, func(t *testing.T) {
			status := 3
			if tc.kind == Live {
				status = 2
			}
			player := fmt.Sprintf(`{"statistics":{"%s":0}}`, tc.field)
			if tc.kind == Matchups {
				player = `{"matchups":[` + player + `]}`
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				switch n {
				case 1, 2:
					fmt.Fprint(w, boxScorePage(status, `{}`, `{}`))
				case 3:
					fmt.Fprint(w, boxScorePage(status, player+`,{"personId":2}`, player))
				case 4, 5, 6:
					fmt.Fprint(w, boxScorePage(status, player, `{}`))
				default:
					fmt.Fprint(w, boxScorePage(status, `{}`, `{}`))
				}
			}))
			defer server.Close()
			s := BaseEventDataScraper{FeedType: BoxScore, BoxScoreType: tc.kind, Period: Full}
			s.Timeout = time.Second
			s.Init()
			defer s.Close()
			fetch := func() error {
				var game map[string]any
				_, err := s.fetchBoxScore(server.URL, "test", "fixture", &game)
				return err
			}
			require.NoError(t, fetch())
			require.EqualValues(t, 3, calls.Load())
			err := fetch()
			require.ErrorIs(t, err, ErrBoxScoreStatsMissing)
			require.ErrorContains(t, err, "awayTeam")
			require.EqualValues(t, 6, calls.Load())
			err = fetch()
			require.ErrorIs(t, err, ErrBoxScoreStatsMissing)
			require.ErrorContains(t, err, "homeTeam, awayTeam")
			require.EqualValues(t, 9, calls.Load())
		})
	}
}

func TestAdvancedRejectsUnrelatedStatistics(t *testing.T) {
	isolatedSite(t)
	const wrong = `{"statistics":{"minutes":"12:00","points":10}}`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, boxScorePage(3, wrong, wrong))
	}))
	defer server.Close()
	s := NewBoxScoreAdvancedScraper(WithBoxScoreAdvancedTimeout(time.Second), WithBoxScoreAdvancedPeriod(Full))
	s.Init()
	defer s.Close()
	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
	require.ErrorIs(t, out.Error, ErrBoxScoreStatsMissing)
	require.Empty(t, out.Output)
	require.EqualValues(t, 3, calls.Load())
}

func TestBoxScoreBackoff(t *testing.T) {
	require.Zero(t, boxScoreBackoff(0, 4))
	require.Zero(t, boxScoreBackoff(-time.Second, 1))
	require.Equal(t, time.Minute, boxScoreBackoff(time.Duration(1<<63-1), 1))
	require.Equal(t, time.Minute, boxScoreBackoff(time.Nanosecond, 1000))
	for attempt, nominal := range []time.Duration{3 * time.Second, 6 * time.Second, 12 * time.Second, 24 * time.Second, 48 * time.Second, 96 * time.Second} {
		for range 32 {
			delay := boxScoreBackoff(3*time.Second, attempt+1)
			require.GreaterOrEqual(t, delay, min(time.Minute, nominal*4/5))
			require.LessOrEqual(t, delay, min(time.Minute, nominal*6/5))
		}
	}
}

func TestIneligibleLiveGame(t *testing.T) {
	isolatedSite(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, boxScorePage(3, `{}`, `{}`))
	}))
	defer server.Close()
	s := NewBoxScoreLiveScraper(WithBoxScoreLiveTimeout(time.Second))
	s.Init()
	defer s.Close()
	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
	require.NoError(t, out.Error)
	require.Empty(t, out.Output)
}
