//go:build unit

package nba

import (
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
			page := func(home, away string) string {
				if tc.kind == Live {
					return boxScorePage(2, home, away)
				}
				return coveragePage(tc.kind.Type(), "", home, away)
			}
			player := fmt.Sprintf(`{"statistics":{"%s":0}}`, tc.field)
			if tc.kind == Tracking {
				player = `{"statistics":{"speed":4}}`
			}
			if tc.kind == Matchups {
				player = `{"matchups":[` + player + `]}`
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				switch n {
				case 1, 2:
					fmt.Fprint(w, page(`{}`, `{}`))
				case 3:
					fmt.Fprint(w, page(player+`,{"personId":2}`, player))
				case 4, 5, 6:
					fmt.Fprint(w, page(player, `{}`))
				default:
					fmt.Fprint(w, page(`{}`, `{}`))
				}
			}))
			defer server.Close()
			s := BaseEventDataScraper{FeedType: BoxScore, BoxScoreType: tc.kind, Period: Full}
			s.Timeout = time.Second
			s.Init()
			defer s.Close()
			fetch := func() error {
				var game map[string]any
				_, err := s.fetchBoxScore(server.URL, model.Matchup{EventID: "test"}, "fixture", &game)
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
		fmt.Fprint(w, coveragePage("advanced", "", wrong, wrong))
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

func coveragePage(resource, flags, home, away string) string {
	key := testCacheKey(resource, 0, 0, 0)
	return fmt.Sprintf(`<script id="__NEXT_DATA__">{"props":{"pageProps":{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":"test","gameStatus":3,%s"homeTeam":{"players":[%s]},"awayTeam":{"players":[%s]}}}}}</script>`, key, flags, home, away)
}

func TestCoverageEvidence(t *testing.T) {
	const zero = `{"personId":1,"statistics":{"speed":0,"assists":6,"fieldGoalPercentage":0.4,"minutes":"12:00","minutesCalculated":"12"}}`
	const real = `{"personId":2,"statistics":{"touches":1}}`
	const placeholder = `{"personId":0,"statistics":{"deflections":0}}`
	const hustle = `{"personId":1,"statistics":{"deflections":3}}`
	const defense = `{"personId":1,"statistics":{"partialPossessions":2}}`
	const pair = `{"personId":1,"matchups":[{"personId":2,"statistics":{"partialPossessions":1}}]}`
	const pt = `"ptAvailable":0,`
	const hs = `"hustleStatus":0,`
	missing, gap := ErrBoxScoreStatsMissing, ErrBoxScoreStatsUnavailable
	for _, tc := range []struct {
		name                      string
		kind                      BoxScoreType
		flags, season, home, away string
		want                      error
	}{
		{"tracking gap", Tracking, pt, "", zero, zero, gap},
		{"tracking unexplained", Tracking, "", "", zero, zero, missing},
		{"tracking available", Tracking, `"ptAvailable":1,`, "", zero, zero, missing},
		{"string flag", Tracking, `"ptAvailable":"0",`, "", zero, zero, missing},
		{"null flag", Tracking, `"ptAvailable":null,`, "", zero, zero, missing},
		{"boolean flag", Tracking, `"ptAvailable":false,`, "", zero, zero, missing},
		{"fraction flag", Tracking, `"ptAvailable":0.1,`, "", zero, zero, missing},
		{"individual zeros", Tracking, "", "", zero + "," + real, real, nil},
		{"tracking contradiction", Tracking, pt, "", real, real, missing},
		{"one team", Tracking, pt, "", real, zero, missing},
		{"hustle gap", Hustle, hs, "", placeholder, placeholder, gap},
		{"empty hustle", Hustle, hs, "", "", "", gap},
		{"hustle contradiction", Hustle, hs, "", hustle, hustle, missing},
		{"mixed", Hustle, hs, "", placeholder + "," + hustle, hustle, missing},
		{"split placeholders", Hustle, hs, "", placeholder, hustle, missing},
		{"placeholder opponent", Matchups, pt, "", `{"matchups":[{"personId":0}]}`, "", missing},
		{"placeholder alone", Hustle, "", "", placeholder, placeholder, missing},
		{"defense gap", Defense, pt, "", "", "", gap},
		{"matchups gap", Matchups, pt, "", "", "", gap},
		{"early defense", Defense, "", "2016-17", "", "", gap},
		{"early matchups", Matchups, "", "1999-00", "", "", gap},
		{"boundary", Defense, "", "2017-18", "", "", missing},
		{"unknown season", Matchups, "", "", "", "", missing},
		{"invalid season", Defense, "", "2016-18", "", "", missing},
		{"partial early", Matchups, "", "2015-16", pair, "", missing},
		{"real early", Defense, pt, "2016-17", defense, defense, nil},
		{"real matchups", Matchups, pt, "", pair, pair, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := gjson.Parse(fmt.Sprintf(`{%s"homeTeam":{"players":[%s]},"awayTeam":{"players":[%s]}}`, tc.flags, tc.home, tc.away))
			require.ErrorIs(t, validateAvailability(game, tc.kind, tc.season), tc.want)
		})
	}
}

// TestMatchupPoints keeps player and team totals distinct on both sides.
func TestMatchupPoints(t *testing.T) {
	isolatedSite(t)
	const home = `{"personId":1628378,"matchups":[{"personId":1629628,"statistics":{"playerPoints":6,"teamPoints":11}}]}`
	const away = `{"personId":1629628,"matchups":[{"personId":1628378,"statistics":{"playerPoints":2,"teamPoints":5}}]}`
	page := coveragePage("matchups", "", home, away)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, page)
	}))
	defer server.Close()
	s := NewBoxScoreMatchupsScraper(WithBoxScoreMatchupsTimeout(time.Second))
	s.Init()
	defer s.Close()

	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
	require.NoError(t, out.Error)
	type points struct {
		playerID     int64
		player, team int32
	}
	var got []points
	for _, row := range out.Output {
		got = append(got, points{row.PlayerID, row.PlayerPoints, row.TeamPoints})
	}
	require.ElementsMatch(t, []points{{1628378, 6, 11}, {1629628, 2, 5}}, got)
}

func TestConfirmedGapSkipsImmediately(t *testing.T) {
	isolatedSite(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, coveragePage("tracking", `"ptAvailable":0,`, "", ""))
	}))
	defer server.Close()
	s := NewBoxScoreTrackingScraper(WithBoxScoreTrackingTimeout(time.Second))
	s.Init()
	defer s.Close()
	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
	require.ErrorIs(t, out.Error, ErrBoxScoreStatsUnavailable)
	require.ErrorContains(t, out.Error, "test nba tracking box score")
	require.Empty(t, out.Output)
	require.EqualValues(t, 1, calls.Load())
}

func TestTrackingGapValidation(t *testing.T) {
	const pt = `"ptAvailable":0,`
	gap := coveragePage("tracking", pt, "", "")
	for name, page := range map[string]string{
		"wrong resource":  coveragePage("traditional", pt, "", ""),
		"wrong game":      strings.Replace(gap, `"gameId":"test"`, `"gameId":"other"`, 1),
		"wrong key":       strings.Replace(gap, "test", "other", 1),
		"no key":          strings.Replace(gap, "initialBoxscoreCacheKey", "absent", 1),
		"invalid players": strings.Replace(gap, "[]", "null", 1),
		"invalid player":  coveragePage("tracking", pt, "null", ""),
		"invalid metric":  coveragePage("tracking", pt, `{"statistics":{"speed":"bad"}}`, ""),
		"invalid JSON":    strings.Replace(gap, pt, pt+",", 1),
	} {
		t.Run(name, func(t *testing.T) {
			isolatedSite(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, page) }))
			defer server.Close()
			s := NewBoxScoreTrackingScraper(WithBoxScoreTrackingTimeout(time.Second))
			s.Init()
			defer s.Close()
			out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
			require.Error(t, out.Error)
			require.NotErrorIs(t, out.Error, ErrBoxScoreStatsUnavailable)
			require.Empty(t, out.Output)
		})
	}
}

func TestTrackingContradictionRecovers(t *testing.T) {
	isolatedSite(t)
	const player = `{"personId":1,"statistics":{"touches":12}}`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flag := 0
		if calls.Add(1) == 2 {
			flag = 1
		}
		fmt.Fprint(w, coveragePage("tracking", fmt.Sprintf(`"ptAvailable":%d,`, flag), player, player))
	}))
	defer server.Close()
	s := NewBoxScoreTrackingScraper(WithBoxScoreTrackingTimeout(time.Second))
	s.Init()
	defer s.Close()
	out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
	require.NoError(t, out.Error)
	require.Len(t, out.Output, 2)
	require.EqualValues(t, 2, calls.Load())
}

// TestCoverageGapVerification exercises both skip sources through the typed decoder.
func TestCoverageGapVerification(t *testing.T) {
	for name, key := range map[string]string{
		"traditional fallback": "null",
		"tracking unavailable": fmt.Sprintf("%q", testCacheKey("tracking", 0, 0, 0)),
	} {
		t.Run(name, func(t *testing.T) {
			isolatedSite(t)
			const game = `{"gameId":"test","gameStatus":3,"whStatus":0,"ptAvailable":0,
     "homeTeam":{"teamId":"bad","players":[]},"awayTeam":{"players":[]}}`
			props := fmt.Sprintf(`{"boxscoreParams":{"initialBoxscoreCacheKey":%s},"game":%s}`, key, game)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, overtimeHTML(props))
			}))
			defer server.Close()
			s := NewBoxScoreTrackingScraper(WithBoxScoreTrackingTimeout(time.Second))
			s.Init()
			defer s.Close()
			out := s.Scrape(model.Matchup{EventID: "test", ShareURL: server.URL})
			require.ErrorContains(t, out.Error, "invalid NBA game")
			require.NotErrorIs(t, out.Error, ErrBoxScoreStatsUnavailable)
			require.Empty(t, out.Output)
		})
	}
}
