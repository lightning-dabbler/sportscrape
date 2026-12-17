//go:build unit

package nba

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func setTestBuild(t *testing.T, id *string) {
	t.Helper()
	old := nextJSBuildID.Swap(id)
	t.Cleanup(func() { nextJSBuildID.Store(old) })
}

func TestPageDeploymentRefresh(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.RawQuery != "period=Q1&type=advanced" || r.UserAgent() != NetworkHeaders["user-agent"] {
			t.Errorf("unexpected request %s %v", r.URL, r.Header)
		}
		switch r.URL.Path {
		case "/game/a/box-score":
			fmt.Fprintf(w, `<script>ignore</script><script type="application/json" id="__NEXT_DATA__">{"buildId":"build%d","props":{"pageProps":{"game":{"gameId":"html","gameStatus":3}}}}</script>`, n)
		case "/_next/data/build1/en/game/a/box-score.json":
			http.NotFound(w, r)
		case "/_next/data/build3/en/game/a/box-score.json":
			fmt.Fprint(w, `{"pageProps":{"game":{"gameId":"json","gameStatus":3}}}`)
		default:
			t.Errorf("unexpected URL %s", r.URL)
		}
	}))
	defer server.Close()
	var s Scraper
	s.Timeout = time.Second
	s.Init()
	defer s.Close()
	setTestBuild(t, nil)
	for _, want := range []string{"html", "html", "json"} {
		got, err := s.fetchPageData(t.Context(), server.URL+"/game/a/box-score?period=Q1&type=advanced", "game", "statistics")
		require.NoError(t, err)
		require.Equal(t, want, gjson.GetBytes(got, "gameId").String())
	}
	require.EqualValues(t, 4, calls.Load())
}

func TestConcurrentPageReads(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/_next/data/id/en/games.json?date=2025-06-11" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		fmt.Fprint(w, `{"pageProps":{"gameCardFeed":{"modules":[]}}}`)
	}))
	defer server.Close()
	var s Scraper
	s.Timeout = 2 * time.Second
	s.Init()
	defer s.Close()
	id := "id"
	setTestBuild(t, &id)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.fetchPageData(t.Context(), server.URL+"/games?date=2025-06-11", "gameCardFeed", "")
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestPageStats(t *testing.T) {
	for _, tc := range []struct {
		game, key string
		missing   bool
	}{
		{`{"gameStatus":3,"homeTeam":{"players":[{"personId":1}]}}`, "statistics", true},
		{`{"gameStatus":3,"awayTeam":{"players":[{"statistics":{}}]}}`, "matchups", true},
		{`{"gameStatus":3,"homeTeam":{"players":[{}]},"awayTeam":{"players":[{"statistics":{}}]}}`, "statistics", false},
		{`{"gameStatus":3,"homeTeam":{"players":[{"matchups":[]}]}}`, "matchups", false},
		{`{"gameStatus":2,"homeTeam":{"players":[{}]}}`, "statistics", false},
		{`{"gameStatus":3,"awayTeam":{"players":[]}}`, "statistics", false},
	} {
		_, err := selectFeed([]byte(`{"game":`+tc.game+`}`), "game", tc.key)
		if tc.missing {
			require.ErrorIs(t, err, ErrBoxScoreStatsMissing)
		} else {
			require.NoError(t, err)
		}
	}
	_, err := selectFeed([]byte(`{"game":{}}`), "game", "statistics")
	require.ErrorContains(t, err, "gameStatus")
	_, err = selectFeed(nil, "game", "statistics")
	require.Error(t, err)
	_, err = nextScript(strings.NewReader("<html>no script</html>"))
	require.Error(t, err)
}

func TestLiveBoxScoreJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/_next/data/id/en/game/test/box-score.json" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		fmt.Fprint(w, `{"pageProps":{"game":{"gameId":"test","gameStatus":2,"homeTeam":{"players":[{"personId":42,"statistics":{"points":17,"minutes":"PT11M41.00S","minutesCalculated":"PT12M"}}]}}}}`)
	}))
	defer server.Close()
	s := NewBoxScoreLiveScraper(WithBoxScoreLiveTimeout(time.Second))
	s.Init()
	defer s.Close()
	id := "id"
	setTestBuild(t, &id)
	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL + "/game/test", EventStatus: 2})
	require.NoError(t, out.Error)
	require.Len(t, out.Output, 1)
	require.EqualValues(t, 17, out.Output[0].Points)
	require.EqualValues(t, 42, out.Output[0].PlayerID)
}

func TestPageRetriesMissingStatistics(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `<script id="__NEXT_DATA__">{"props":{"pageProps":{"game":{"gameStatus":3,"homeTeam":{"players":[{"personId":42}]}}}}}</script>`)
	}))
	defer server.Close()
	var s Scraper
	s.Timeout = time.Second
	s.FetchAttempts = 2
	s.Init()
	defer s.Close()
	setTestBuild(t, nil)
	var payload jsonresponse.BoxScoreAdvancedJSON
	err := s.fetchFeed(server.URL, "game", "statistics", &payload.Props.PageProps.Game)
	require.ErrorIs(t, err, ErrBoxScoreStatsMissing)
	require.EqualValues(t, 2, calls.Load())
}

func TestPageErrors(t *testing.T) {
	for _, tc := range []struct {
		status, requests int
		message          string
	}{
		{403, 1, "403 Forbidden"},
		{429, 2, "429 Too Many Requests"},
		{503, 2, "503 Service Unavailable"},
		{200, 1, "missing NBA pageProps.game"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if !strings.HasPrefix(r.URL.Path, "/_next/data/") {
					t.Errorf("unexpected HTML request: %v", r.URL)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{"pageProps":{"unexpected":true}}`)
			}))
			defer server.Close()
			id := "id"
			setTestBuild(t, &id)
			s := Scraper{Timeout: time.Second, FetchAttempts: 2}
			s.Init()
			defer s.Close()
			err := s.fetchFeed(server.URL+"/game", "game", "statistics", nil)
			require.ErrorContains(t, err, tc.message)
			require.EqualValues(t, tc.requests, calls.Load())
		})
	}
}

func TestRetryAfter(t *testing.T) {
	for _, value := range []string{"invalid", "-1", ""} {
		require.Zero(t, parseRetryAfter(value))
	}
	delay, ok := retryDelay(&pageError{status: 429, retryAfter: parseRetryAfter("7")}, time.Second)
	require.True(t, ok)
	require.Equal(t, 7*time.Second, delay)
	require.InDelta(t, 60, parseRetryAfter(time.Now().UTC().Add(time.Minute).Format(http.TimeFormat)).Seconds(), 2)
}

func TestSharedAttemptDeadline(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(350 * time.Millisecond):
		}
		if n == 1 {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<script id="__NEXT_DATA__">{"props":{"pageProps":{"game":{"gameStatus":3}}}}</script>`)
	}))
	defer server.Close()
	stale := "old"
	setTestBuild(t, &stale)
	s := Scraper{Timeout: 550 * time.Millisecond, FetchAttempts: 1}
	s.Init()
	defer s.Close()
	var game json.RawMessage
	err := s.fetchFeed(server.URL+"/game", "game", "statistics", &game)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.EqualValues(t, 2, calls.Load())
}

func TestConcurrentBuildRefresh(t *testing.T) {
	old := "old"
	setTestBuild(t, &old)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_next/data/old/en/games.json":
			http.NotFound(w, r)
		case "/games":
			fmt.Fprint(w, `<script id="__NEXT_DATA__">{"buildId":"new","props":{"pageProps":{"gameCardFeed":{"modules":[]}}}}</script>`)
		case "/_next/data/new/en/games.json":
			fmt.Fprint(w, `{"pageProps":{"gameCardFeed":{"modules":[]}}}`)
		default:
			t.Errorf("unexpected URL %v", r.URL)
		}
	}))
	defer server.Close()
	s := Scraper{Timeout: 2 * time.Second}
	s.Init()
	defer s.Close()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var feed json.RawMessage
			if err := s.fetchFeed(server.URL+"/games", "gameCardFeed", "", &feed); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, "new", *nextJSBuildID.Load())
}

func TestNBAInitialization(t *testing.T) {
	ms := NewMatchupScraper(WithMatchupTimeout(time.Second), WithMatchupDate("invalid"))
	ms.Init()
	require.ErrorContains(t, ms.Scrape().Error, "invalid NBA date")
	ms.Close()
	ms.Close()
	bs := NewBoxScoreAdvancedScraper()
	bs.Init()
	m := model.Matchup{ShareURL: "https://www.nba.com/game/test"}
	require.ErrorContains(t, bs.Scrape(m).Error, "timeout")
	bs.Timeout = time.Second
	bs.Init()
	require.NoError(t, bs.initErr)
	client := bs.client
	bs.Init()
	require.Same(t, client, bs.client)
	bs.Close()
	bs.Close()
	require.Nil(t, bs.client)
	require.ErrorContains(t, bs.Scrape(m).Error, "not initialized")
	var base BaseEventDataScraper
	base.Init()
	require.ErrorContains(t, base.initErr, "FeedType")
	base.FeedType = BoxScore
	base.Init()
	require.ErrorContains(t, base.initErr, "BoxScoreType")
}

// Set NBA_BENCH_JSON to a local Next.js advanced box score response to
// benchmark a real payload. The default fixture keeps this benchmark offline.
func BenchmarkBoxScorePage(b *testing.B) {
	player := `{"personId":1,"firstName":"Test","familyName":"Player","position":"G","statistics":{"minutes":"28:39","offensiveRating":107.5,"defensiveRating":108.4,"estimatedNetRating":-1,"pace":99,"usagePercentage":0.26,"possessions":62}}`
	team := `{"players":[` + strings.Repeat(player+",", 14) + player + `]}`
	game := `{"gameStatus":3,"homeTeam":` + team + `,"awayTeam":` + team + `}`
	data := []byte(`{"pageProps":{"game":` + game + `,"playByPlay":{"actions":[` + strings.Repeat(`{"description":"`+strings.Repeat("x", 700)+`"},`, 500) + `{}]}}}`)
	if file := os.Getenv("NBA_BENCH_JSON"); file != "" {
		var err error
		data, err = os.ReadFile(file)
		require.NoError(b, err)
	}
	var expected jsonresponse.BoxScoreAdvancedJSON
	require.NoError(b, json.Unmarshal(data, &expected.Props))
	require.NotEmpty(b, expected.Props.PageProps.Game.HomeTeam.Players)
	for _, method := range []string{"full", "rawMessage", "selective"} {
		b.Run(method, func(b *testing.B) {
			for b.Loop() {
				var payload jsonresponse.BoxScoreAdvancedJSON
				var err error
				switch method {
				case "full":
					err = json.Unmarshal(data, &payload.Props)
				case "rawMessage":
					var raw struct {
						PageProps struct {
							Game json.RawMessage `json:"game"`
						} `json:"pageProps"`
					}
					if err = json.Unmarshal(data, &raw); err == nil {
						err = json.Unmarshal(raw.PageProps.Game, &payload.Props.PageProps.Game)
					}
				case "selective":
					var part []byte
					if part, err = selectFeed(data, "pageProps.game", "statistics"); err == nil {
						err = json.Unmarshal(part, &payload.Props.PageProps.Game)
					}
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
