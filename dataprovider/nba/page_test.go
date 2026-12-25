//go:build unit

package nba

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/internal/nextjs"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPageStats(t *testing.T) {
	const ok = `[{"statistics":{"points":0}},{"personId":42}]`
	const pairs = `[{"matchups":[{"statistics":{"matchupMinutes":"2:00"}}]}]`
	for _, tc := range []struct {
		home, away string
		kind       BoxScoreType
		missing    bool
	}{
		{ok, ok, Traditional, false},
		{ok, `[{"statistics":{}}]`, Traditional, true},
		{`[{"personId":1}]`, ok, Traditional, true},
		{"[]", "[]", Traditional, true},
		{pairs, pairs, Matchups, false},
		{pairs, `[{"matchups":[]}]`, Matchups, true},
		{ok, ok, Matchups, true},
	} {
		game := gjson.Parse(fmt.Sprintf(`{"homeTeam":{"players":%s},"awayTeam":{"players":%s}}`, tc.home, tc.away))
		err := validateAvailability(game, tc.kind, "")
		if tc.missing {
			require.ErrorIs(t, err, ErrBoxScoreStatsMissing)
		} else {
			require.NoError(t, err)
		}
	}
	for _, bad := range []string{`{}`, `{"homeTeam":{"players":[]},"awayTeam":{"players":[{"statistics":false}]}}`} {
		err := validateAvailability(gjson.Parse(bad), Traditional, "")
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrBoxScoreStatsMissing)
	}
}

func isolatedSite(t *testing.T) {
	old := site
	site = new(nextjs.Site)
	t.Cleanup(func() { site = old })
}

func TestLiveBoxScoreJSON(t *testing.T) {
	isolatedSite(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/game/test/box-score" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		fmt.Fprint(w, boxScorePage(2, `{"personId":42,"statistics":{"points":17,"minutes":"PT11M41.00S","minutesCalculated":"PT12M"}}`, `{"personId":43,"statistics":{"points":0}}`))
	}))
	defer server.Close()
	s := NewBoxScoreLiveScraper(WithBoxScoreLiveTimeout(time.Second))
	s.Init()
	defer s.Close()

	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL + "/game/test", EventStatus: 2})
	require.NoError(t, out.Error)
	require.Len(t, out.Output, 2)
	require.EqualValues(t, 17, out.Output[0].Points)
	require.EqualValues(t, 42, out.Output[0].PlayerID)
}

func TestPageRetriesMissingStatistics(t *testing.T) {
	isolatedSite(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, coveragePage("advanced", "", `{"personId":42}`, ""))
	}))
	defer server.Close()
	var s BaseEventDataScraper
	s.FeedType = BoxScore
	s.BoxScoreType = Advanced
	s.Timeout = time.Second
	s.FetchAttempts = 2
	s.Init()
	defer s.Close()

	var payload jsonresponse.BoxScoreAdvancedJSON
	_, err := s.fetchBoxScore(server.URL, model.Matchup{EventID: "test"}, "", &payload.Props.PageProps.Game)
	require.ErrorIs(t, err, ErrBoxScoreStatsMissing)
	require.EqualValues(t, 2, calls.Load())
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

// An unreadable tipoff must fail the scrape, not return an empty success.
func TestMatchupUnreadableTipoff(t *testing.T) {
	page := schedulePage(
		scheduleCard("0022300570", "GSW", "UTA", "2024-01-18T02:00:00Z"),
		scheduleCard("0022300571", "LAL", "DAL", "first"),
		scheduleCard("0022300572", "NYK", "BOS", "second"),
	)
	transport := injuryTransport(func(*http.Request) (int, []byte) { return 200, page })
	check := func(t *testing.T, err error, failed, rows int) {
		t.Helper()
		require.ErrorContains(t, err, "NBA game 0022300571")
		require.Equal(t, 2, failed)
		require.Zero(t, rows)
	}
	t.Run("matchup", func(t *testing.T) {
		isolatedSite(t)
		s := NewMatchupScraper(WithMatchupDate("2024-01-17"), WithMatchupTimeout(time.Second))
		s.Init()
		defer s.Close()
		s.client.Transport = transport
		out := s.Scrape()
		check(t, out.Error, int(out.Context.Errors), len(out.Output))
	})
	t.Run("matchup periods", func(t *testing.T) {
		isolatedSite(t)
		s := NewMatchupPeriodsScraper(WithMatchupPeriodsDate("2024-01-17"), WithMatchupPeriodsTimeout(time.Second))
		s.Init()
		defer s.Close()
		s.client.Transport = transport
		out := s.Scrape()
		check(t, out.Error, int(out.Context.Errors), len(out.Output))
	})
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
					if part, err = nextjs.SelectFeed(data, "pageProps.game", func(game gjson.Result) error { return validateAvailability(game, Advanced, "") }); err == nil {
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

// TestGameMinutes checks duration conversion and fallback values without a playing-time cap.
func TestGameMinutes(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want float32
	}{
		{"", 0}, {"0", 0}, {"1", 1}, {"1.5", 1.5}, {"-77:0-7", 0}, {"-79:0-12", 0}, {"95:09", 95.15}, {"28:39", 28.65}, {"PT10M30.00S", 10.5}, {"PT12M", 12}, {"NaN", 0}, {"Inf", 0}, {"-1", 0}, {"garbage", 0},
	} {
		g := gameMinutes{}
		require.Equal(t, tc.want, g.parse(1, "minutes", tc.raw), tc.raw)
	}
	require.Equal(t, float32(51.5), gameMinutes{}.parse(1, "minutes", "51:30"))
}

// TestFinalAttemptRecoversFromHTML checks that the last retry preserves the original query.
func TestFinalAttemptRecoversFromHTML(t *testing.T) {
	isolatedSite(t)
	key := testCacheKey("traditional", 1, 1, 2)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.RawQuery != "period=1stHalf&type=traditional" {
			t.Errorf("lost query %s", r.URL)
		}
		switch n {
		case 1, 3:
			if r.URL.Path != "/game/box-score" {
				t.Errorf("expected HTML, got %s", r.URL)
			}
			fmt.Fprintf(w, `<script id="__NEXT_DATA__">{"buildId":"build","props":{"pageProps":{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":"test","gameStatus":3,"homeTeam":{"players":[{"statistics":{"points":10}}]},"awayTeam":{"players":[{"statistics":{"points":11}}]}}}}}</script>`, key)
		case 2:
			if !strings.HasSuffix(r.URL.Path, ".json") {
				t.Errorf("expected JSON, got %s", r.URL)
			}
			fmt.Fprintf(w, `{"pageProps":{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":"test","gameStatus":3,"homeTeam":{"players":[{"personId":1}]},"awayTeam":{"players":[]}}}}`, key)
		default:
			t.Errorf("extra request")
		}
	}))
	defer server.Close()
	s := NewBoxScoreTraditionalScraper(WithBoxScoreTraditionalTimeout(time.Second), WithBoxScoreTraditionalPeriod(H1))
	s.FetchAttempts = 2
	s.Init()
	defer s.Close()
	for range 2 {
		out := s.Scrape(model.Matchup{ShareURL: server.URL + "/game"})
		require.NoError(t, out.Error)
		require.Len(t, out.Output, 2)
	}
	require.EqualValues(t, 3, calls.Load())
}

// TestQuarterRetry rejects a valid full-game payload and exports only the
// requested quarter on recovery. A transient HTTP error also consumes one attempt.
func TestQuarterRetry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		key    string
	}{
		{"wrong range", http.StatusOK, testCacheKey("traditional", 0, 0, 0)},
		{"service unavailable", http.StatusServiceUnavailable, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatedSite(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key, points := testCacheKey("traditional", 1, 1, 1), 2
				if calls.Add(1) == 1 {
					if tc.status != http.StatusOK {
						http.Error(w, "temporarily unavailable", tc.status)
						return
					}
					key, points = tc.key, 20
				}
				team := fmt.Sprintf(`{"players":[{"personId":1,"statistics":{"points":%d}}]}`, points)
				fmt.Fprint(w, overtimeHTML(fmt.Sprintf(`{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":"test","gameStatus":3,"period":4,"homeTeam":%s,"awayTeam":%s}}`, key, team, team)))
			}))
			defer server.Close()
			s := NewBoxScoreTraditionalScraper(WithBoxScoreTraditionalTimeout(time.Second), WithBoxScoreTraditionalPeriod(Q1))
			s.FetchAttempts = 2
			s.Init()
			defer s.Close()
			out := s.Scrape(model.Matchup{ShareURL: server.URL, EventID: "test"})
			require.NoError(t, out.Error)
			require.Len(t, out.Output, 2)
			require.EqualValues(t, 2, out.Output[0].Points)
			require.EqualValues(t, 2, calls.Load())
		})
	}
}
