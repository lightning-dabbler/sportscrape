//go:build unit

package nba

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// fallbackPage keeps missing fields distinct from explicit JSON nulls.
type fallbackPage struct {
	Game    map[string]any    `json:"game"`
	Query   map[string]any    `json:"initialQueryParams"`
	Params  map[string]any    `json:"boxscoreParams"`
	View    map[string]string `json:"view"`
	Options any               `json:"periodOptions"`
}

// fallbackTeam retains the traditional metrics and the two shared defense fields.
func fallbackTeam(id, points, attempts, rebounds, steals, blocks int) map[string]any {
	stats := map[string]any{"points": points, "fieldGoalsAttempted": attempts, "reboundsTotal": rebounds, "steals": steals, "blocks": blocks}
	return map[string]any{"players": []any{map[string]any{"personId": id, "statistics": stats}}}
}

// newFallbackPage creates an independent page for each case.
func newFallbackPage(id, feed, period string) fallbackPage {
	p := fallbackPage{
		Game: map[string]any{"gameId": id, "gameStatus": 3, "period": 4, "whStatus": 0, "ptAvailable": 0, "hustleStatus": 1,
			"homeTeam": fallbackTeam(1, 8, 6, 0, 0, 1), "awayTeam": fallbackTeam(2, 9, 8, 1, 1, 0)},
		Query:  map[string]any{"type": feed},
		Params: map[string]any{"initialBoxscoreCacheKey": nil, "defaultRangeString": nil},
		View:   map[string]string{"id": "box-score"},
	}
	if period != "" {
		p.Query["period"] = period
	}
	return p
}

func (p fallbackPage) props(t *testing.T) gjson.Result {
	t.Helper()
	body, err := json.Marshal(p)
	require.NoError(t, err)
	return gjson.ParseBytes(body)
}

func TestTraditionalOnlyRequests(t *testing.T) {
	for _, kind := range []BoxScoreType{Traditional, Advanced, Misc, Scoring, Usage, FourFactors, Tracking, Hustle, Defense, Matchups} {
		periods := []Period{UndefinedPeriod}
		if kind.usesPeriod() {
			periods = []Period{Full, Q1, Q2, Q3, Q4, H1, H2, AllOT}
		}
		for _, period := range periods {
			t.Run(kind.Type()+"/"+period.Period(), func(t *testing.T) {
				query := period.Period()
				if period == UndefinedPeriod {
					query = ""
				}
				p := newFallbackPage("test", kind.Type(), query)
				if period == AllOT {
					p.Game["period"] = 6
				}
				s := BaseEventDataScraper{BoxScoreType: kind, Period: period}
				err := s.validateBoxScore(p.props(t), model.Matchup{EventID: "test"}, 0, nil)
				if kind == Traditional && period == Full {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, ErrBoxScoreStatsUnavailable)
				}
			})
		}
	}
}

func TestAmbiguousTraditionalFallback(t *testing.T) {
	for name, change := range map[string]func(*fallbackPage){
		"missing flag":      func(p *fallbackPage) { delete(p.Game, "whStatus") },
		"string flag":       func(p *fallbackPage) { p.Game["whStatus"] = "0" },
		"positive flag":     func(p *fallbackPage) { p.Game["whStatus"] = 1 },
		"missing key":       func(p *fallbackPage) { delete(p.Params, "initialBoxscoreCacheKey") },
		"string key":        func(p *fallbackPage) { p.Params["initialBoxscoreCacheKey"] = "null" },
		"invalid range":     func(p *fallbackPage) { p.Params["defaultRangeString"] = 42 },
		"populated options": func(p *fallbackPage) { p.Options = []string{"All"} },
		"missing identity":  func(p *fallbackPage) { p.Query = nil },
		"wrong game":        func(p *fallbackPage) { p.Game["gameId"] = "other" },
		"wrong view":        func(p *fallbackPage) { p.View["id"] = "summary" },
		"wrong feed":        func(p *fallbackPage) { p.Query["type"] = "usage" },
		"missing period":    func(p *fallbackPage) { delete(p.Query, "period") },
		"wrong period":      func(p *fallbackPage) { p.Query["period"] = "All" },
		"empty team":        func(p *fallbackPage) { p.Game["awayTeam"] = map[string]any{"players": []any{}} },
		"missing team":      func(p *fallbackPage) { delete(p.Game, "homeTeam") },
		"placeholder":       func(p *fallbackPage) { p.Game["homeTeam"] = fallbackTeam(0, 8, 6, 1, 1, 1) },
		"malformed team": func(p *fallbackPage) {
			team := fallbackTeam(1, 8, 6, 1, 1, 1)
			team["teamId"] = "bad"
			p.Game["homeTeam"] = team
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newFallbackPage("test", "traditional", "Q1")
			change(&p)
			s := BaseEventDataScraper{BoxScoreType: Traditional, Period: Q1}
			require.ErrorIs(t, s.validateBoxScore(p.props(t), model.Matchup{EventID: "test"}, 0, nil), ErrBoxScoreStatsMissing)
		})
	}
}

func TestTraditionalRosterEvidence(t *testing.T) {
	for kind, field := range map[BoxScoreType]string{
		Usage: "usagePercentage", Tracking: "touches", Defense: "partialPossessions", Advanced: "offensiveRating",
		Hustle: "deflections", Misc: "pointsPaint", Scoring: "percentagePoints2pt", FourFactors: "teamTurnoverPercentage", Matchups: "matchupFieldGoalsAttempted",
	} {
		t.Run(kind.Type(), func(t *testing.T) {
			stats := map[string]any{"points": 0, "fieldGoalsAttempted": 1, "reboundsTotal": 0, "blocks": 0}
			player := map[string]any{"personId": 1, "statistics": stats}
			check := func(want bool) {
				b, err := json.Marshal([]any{player})
				require.NoError(t, err)
				require.Equal(t, want, traditionalRoster(gjson.ParseBytes(b), kind))
			}
			check(true)
			stats[field] = 0
			check(false)
			delete(stats, field)
			stats["points"] = "bad"
			check(false)
		})
	}
}

// The three reported pages all returned traditional players, including
// steals and blocks that also appear in defense box scores.
func TestReportedTraditionalOnlyGames(t *testing.T) {
	for _, tc := range []struct {
		slug, id, feed, period string
		home, away             map[string]any
	}{
		{"lal-vs-gsw", "0012300003", "usage", "All", fallbackTeam(203952, 6, 6, 3, 0, 0), fallbackTeam(1629020, 6, 4, 7, 1, 0)},
		{"gsw-vs-por", "0012600033", "defense", "", fallbackTeam(1630166, 23, 13, 2, 0, 0), fallbackTeam(1631207, 23, 18, 8, 4, 0)},
		{"gsw-vs-dal", "1522600004", "defense", "", fallbackTeam(1643547, 9, 14, 6, 1, 1), fallbackTeam(1642865, 21, 13, 10, 0, 0)},
	} {
		t.Run(tc.slug, func(t *testing.T) {
			isolatedSite(t)
			p := newFallbackPage(tc.id, tc.feed, tc.period)
			p.Game["homeTeam"], p.Game["awayTeam"] = tc.home, tc.away
			page := overtimeHTML(p.props(t).Raw)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Query().Get("type") != tc.feed || r.URL.Query().Get("period") != tc.period {
					t.Errorf("unexpected query %s", r.URL)
				}
				fmt.Fprint(w, page)
			}))
			defer server.Close()
			s := BaseEventDataScraper{FeedType: BoxScore, BoxScoreType: Defense}
			if tc.feed == "usage" {
				s.BoxScoreType, s.Period = Usage, Full
			}
			s.Timeout = time.Second
			s.Init()
			defer s.Close()
			m := model.Matchup{EventID: tc.id, ShareURL: server.URL + "/game/" + tc.slug + "-" + tc.id}
			ctx := s.ConstructContext(m)
			var game map[string]any
			_, err := s.fetchPeriodBoxScore(m, &ctx, "fixture", &game)
			require.ErrorIs(t, err, ErrBoxScoreStatsUnavailable)
			require.Empty(t, game)
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestOrdinaryUsageWithPartialMetadata(t *testing.T) {
	s := BaseEventDataScraper{BoxScoreType: Usage, Period: Full}
	for _, field := range []string{"none", "periodOptions", "defaultRangeString", "initialBoxscoreCacheKey"} {
		t.Run(field, func(t *testing.T) {
			p := newFallbackPage("test", "usage", "All")
			p.Options = []string{"All"}
			p.Params["initialBoxscoreCacheKey"] = "populated"
			p.Params["defaultRangeString"] = "0-28800"
			switch field {
			case "periodOptions":
				p.Options = nil
			case "none":
				p.Params = nil
			default:
				p.Params[field] = nil
			}
			for _, team := range []string{"homeTeam", "awayTeam"} {
				p.Game[team] = map[string]any{"players": []any{map[string]any{"personId": 1, "statistics": map[string]any{"usagePercentage": 0}}}}
			}
			require.NoError(t, s.validateBoxScore(p.props(t), model.Matchup{EventID: "test"}, 0, nil))
		})
	}
}

func TestTraditionalFallbackEligibility(t *testing.T) {
	s := BaseEventDataScraper{BoxScoreType: Traditional, Period: AllOT}
	for _, tc := range []struct {
		name, query           string
		status, end, expected int
		want                  error
	}{
		{"regulation", "AllOT", 3, 4, 0, nil},
		{"discover single", "AllOT", 3, 5, 0, errSingleOvertime},
		{"single", "OT1", 3, 5, 5, ErrBoxScoreStatsUnavailable},
		{"wrong query", "AllOT", 3, 5, 5, ErrBoxScoreStatsMissing},
		{"wrong count", "AllOT", 3, 5, 6, ErrBoxScoreStatsMissing},
		{"scheduled", "AllOT", 1, 1, 0, nil},
		{"ongoing", "AllOT", 2, 5, 0, nil},
		{"postponed", "AllOT", 4, 1, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newFallbackPage("test", "traditional", tc.query)
			p.Game["gameStatus"], p.Game["period"] = tc.status, tc.end
			require.ErrorIs(t, s.validateBoxScore(p.props(t), model.Matchup{EventID: "test"}, tc.expected, nil), tc.want)
		})
	}
}

func TestTraditionalFallbackRetrieval(t *testing.T) {
	isolatedSite(t)
	p := newFallbackPage("test", "traditional", "Q1")
	gap := p.props(t).Raw
	p.Query["period"] = "All"
	inconsistent := p.props(t).Raw
	// The genuine quarter has fewer points than the full-game fallback.
	p.Game["homeTeam"] = fallbackTeam(1, 2, 2, 0, 0, 0)
	p.Game["awayTeam"] = fallbackTeam(2, 3, 2, 1, 0, 0)
	delete(p.Game, "whStatus")
	body, err := json.Marshal(map[string]any{"game": p.Game})
	require.NoError(t, err)
	valid := overtimeHTML(string(body))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".json") {
			switch {
			case strings.Contains(r.URL.Path, "/gap/"):
				fmt.Fprintf(w, `{"pageProps":%s}`, gap)
			case strings.Contains(r.URL.Path, "/valid/"):
				fmt.Fprintf(w, `{"pageProps":%s}`, body)
			case strings.Contains(r.URL.Path, "/bad/"):
				fmt.Fprintf(w, `{"pageProps":%s`, gap)
			default:
				fmt.Fprintf(w, `{"pageProps":%s}`, inconsistent)
			}
			return
		}
		fmt.Fprint(w, valid)
	}))
	defer server.Close()
	s := NewBoxScoreTraditionalScraper(WithBoxScoreTraditionalTimeout(time.Second), WithBoxScoreTraditionalPeriod(Q1))
	s.FetchAttempts = 2
	s.Init()
	defer s.Close()
	fetch := func(path string) ([]model.BoxScoreTraditional, error) {
		out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL + "/" + path})
		return out.Output, out.Error
	}
	// Discover the build on HTML, then exercise the JSON route.
	rows, err := fetch("control")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	// Each subtest shares the initialized scraper but has its own response.
	t.Run("concurrent", func(t *testing.T) {
		for _, tc := range []struct {
			path string
			rows int
			want error
		}{
			{"gap", 0, ErrBoxScoreStatsUnavailable},
			{"valid", 2, nil},
			{"recover", 2, nil},
		} {
			t.Run(tc.path, func(t *testing.T) {
				t.Parallel()
				rows, err := fetch(tc.path)
				require.ErrorIs(t, err, tc.want)
				require.Len(t, rows, tc.rows)
				if tc.rows > 0 {
					require.EqualValues(t, 5, rows[0].Points+rows[1].Points)
				}
			})
		}
	})
	rows, err = fetch("bad")
	require.ErrorContains(t, err, "malformed")
	require.Empty(t, rows)
}
