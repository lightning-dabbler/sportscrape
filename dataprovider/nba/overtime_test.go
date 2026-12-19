//go:build unit

package nba

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
)

func overtimeProps(id, resource string, period, start, end int) string {
	span := fmt.Sprintf(`{"rangeType":1,"startPeriod":%d,"endPeriod":%d}`, start, end)
	key := fmt.Sprintf(`{"gameId":%q,"resource":%q,"rangePeriod":%q}`, id, resource, span)
	team := `{"players":[{"statistics":{"minutes":"4:00","points":2,"offensiveRating":100,"pointsPaint":0,"percentagePoints2pt":1,"usagePercentage":0.1,"teamTurnoverPercentage":0}}]}`
	return fmt.Sprintf(`{"game":{"gameId":%q,"gameStatus":3,"period":%d,"homeTeam":%s,"awayTeam":%s},"boxscoreParams":{"initialBoxscoreCacheKey":%q}}`, id, period, team, team, key)
}

func overtimeHTML(props string) string {
	return `<script id="__NEXT_DATA__">{"buildId":"test","props":{"pageProps":` + props + `}}</script>`
}

func TestOvertimeSelection(t *testing.T) {
	isolatedSite(t)
	for _, kind := range []BoxScoreType{Traditional, Advanced, Misc, Scoring, Usage, FourFactors} {
		t.Run(kind.Type(), func(t *testing.T) {
			s := BaseEventDataScraper{FeedType: BoxScore, BoxScoreType: kind, Period: AllOT}
			s.Timeout = time.Second
			s.FetchAttempts = 1
			s.Init()
			defer s.Close()
			for _, tc := range []struct {
				status string
				period int
				query  string
			}{
				{"Final", 4, ""}, {"Final/OT", 5, "OT1"}, {"Final/OT2", 6, "AllOT"}, {"Final/OT3", 7, "AllOT"},
				{"", 5, "AllOT,OT1"}, {"unknown", 6, "AllOT"}, {"", 4, "AllOT"},
			} {
				t.Run(fmt.Sprintf("%s-%d", tc.status, tc.period), func(t *testing.T) {
					var mu sync.Mutex
					var queries []string
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						q := r.URL.Query()
						if q.Get("type") != kind.Type() {
							t.Errorf("wrong resource %s", r.URL)
						}
						mu.Lock()
						queries = append(queries, q.Get("period"))
						mu.Unlock()
						props := overtimeProps("test", kind.Type(), tc.period, 5, tc.period)
						if strings.HasSuffix(r.URL.Path, ".json") {
							fmt.Fprintf(w, `{"pageProps":%s}`, props)
						} else {
							fmt.Fprint(w, overtimeHTML(props))
						}
					}))
					defer server.Close()
					m := model.Matchup{EventID: "test", EventStatusText: tc.status, ShareURL: server.URL + "/game"}
					ctx := s.ConstructContext(m)
					var game map[string]any
					_, err := s.fetchPeriodBoxScore(m, &ctx, "test", &game)
					require.NoError(t, err)
					mu.Lock()
					defer mu.Unlock()
					require.Equal(t, tc.query, strings.Join(queries, ","))
					if tc.status == "Final" {
						require.Empty(t, queries)
						require.Equal(t, m.ShareURL, ctx.URL)
						return
					}
					require.Contains(t, ctx.URL, "period="+queries[len(queries)-1]+"&")
				})
			}
		})
	}
}

func TestOvertimeValidation(t *testing.T) {
	good := overtimeProps("game", "advanced", 6, 5, 6)
	for name, bad := range map[string]string{
		"full game":          overtimeProps("game", "advanced", 6, 0, 0),
		"one period":         overtimeProps("game", "advanced", 6, 5, 5),
		"wrong game":         overtimeProps("other", "advanced", 6, 5, 6),
		"wrong cache ID":     strings.Replace(good, `\"game\"`, `\"other\"`, 1),
		"wrong feed":         overtimeProps("game", "usage", 6, 5, 6),
		"missing metadata":   strings.Replace(good, "boxscoreParams", "missing", 1),
		"malformed range":    strings.Replace(good, "rangePeriod", "invalid", 1),
		"wrong range type":   strings.Replace(good, `rangeType\\\":1`, `rangeType\\\":0`, 1),
		"wrong final period": overtimeProps("game", "advanced", 4, 5, 6),
	} {
		t.Run(name, func(t *testing.T) {
			isolatedSite(t)
			require.NotEqual(t, good, bad)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 2 {
					if !strings.HasSuffix(r.URL.Path, ".json") {
						t.Errorf("expected JSON on attempt 2")
					}
					fmt.Fprintf(w, `{"pageProps":%s}`, bad)
					return
				}
				if strings.HasSuffix(r.URL.Path, ".json") {
					t.Errorf("expected HTML on attempt %d", n)
				}
				fmt.Fprint(w, overtimeHTML(bad))
			}))
			defer server.Close()
			s := NewBoxScoreAdvancedScraper(WithBoxScoreAdvancedPeriod(AllOT), WithBoxScoreAdvancedTimeout(time.Second))
			s.Init()
			defer s.Close()
			out := s.Scrape(model.Matchup{ShareURL: server.URL, EventID: "game", EventStatusText: "Final/OT2"})
			require.ErrorIs(t, out.Error, ErrBoxScoreStatsMissing)
			require.ErrorContains(t, out.Error, "overtime")
			require.Empty(t, out.Output)
			require.EqualValues(t, 3, calls.Load())
		})
	}
}

func TestConcurrentOvertimeRecovery(t *testing.T) {
	isolatedSite(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, end := "double", 6
		if strings.Contains(r.URL.Path, "single") {
			id, end = "single", 5
		}
		start := 5
		if id == "single" && calls.Add(1) == 1 {
			start = 0
		}
		props := overtimeProps(id, "advanced", end, start, end)
		if strings.HasSuffix(r.URL.Path, ".json") {
			fmt.Fprintf(w, `{"pageProps":%s}`, props)
		} else {
			fmt.Fprint(w, overtimeHTML(props))
		}
	}))
	defer server.Close()
	s := NewBoxScoreAdvancedScraper(WithBoxScoreAdvancedPeriod(AllOT), WithBoxScoreAdvancedTimeout(time.Second))
	s.FetchAttempts = 2
	s.Init()
	defer s.Close()
	var wg sync.WaitGroup
	for _, tc := range []struct{ id, status, query string }{{"single", "Final/OT", "OT1"}, {"double", "Final/OT2", "AllOT"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := s.Scrape(model.Matchup{EventID: tc.id, EventStatusText: tc.status, ShareURL: server.URL + "/" + tc.id})
			if out.Error != nil || len(out.Output) != 2 || !strings.Contains(out.Context.URL, "period="+tc.query+"&") {
				t.Errorf("%s: %s returned %d rows, error %v", tc.id, out.Context.URL, len(out.Output), out.Error)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, AllOT, s.Period)
}
