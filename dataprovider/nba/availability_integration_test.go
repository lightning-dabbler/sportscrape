//go:build integration

package nba

import (
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/lightning-dabbler/sportscrape/scraper"
	"github.com/stretchr/testify/require"
)

func TestNBABoxScoreCoverage(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}
	const timeout = 30 * time.Second
	checkCoverage(t, NewBoxScoreMatchupsScraper(WithBoxScoreMatchupsTimeout(timeout)), Matchups, func(r model.BoxScoreMatchups) (bool, bool) {
		return r.PlayerID > 0 && r.OpponentPlayerID > 0, r.PartialPossessions > 0
	})
	checkCoverage(t, NewBoxScoreDefenseScraper(WithBoxScoreDefenseTimeout(timeout)), Defense, func(r model.BoxScoreDefense) (bool, bool) { return r.PlayerID > 0, r.PartialPossessions > 0 })
	checkCoverage(t, NewBoxScoreTrackingScraper(WithBoxScoreTrackingTimeout(timeout)), Tracking, func(r model.BoxScoreTracking) (bool, bool) { return r.PlayerID > 0, r.Touches > 0 })
	checkCoverage(t, NewBoxScoreHustleScraper(WithBoxScoreHustleTimeout(timeout)), Hustle, func(r model.BoxScoreHustle) (bool, bool) { return r.PlayerID > 0, r.Deflections > 0 })
}

func checkCoverage[T any](t *testing.T, s scraper.EventDataScraper[model.Matchup, T], kind BoxScoreType, check func(T) (bool, bool)) {
	s.Init()
	defer s.Close()
	cases := map[BoxScoreType][]struct {
		id, season  string
		unavailable bool
	}{
		Matchups: {
			{"0021900669", "2019-20", true},
			{"0021700001", "2017-18", false},
		},
		Defense: {
			{"0041600405", "2016-17", true},
			{"0022300650", "2023-24", false},
		},
		Tracking: {
			{"0022300383", "2023-24", true},
			{"0022300650", "2023-24", false},
		},
		Hustle: {
			{"0021500001", "2015-16", true},
			{"0022300650", "2023-24", false},
		},
	}
	for _, tc := range cases[kind] {
		t.Run(kind.Type()+"/"+tc.id, func(t *testing.T) {
			out := s.Scrape(model.Matchup{EventID: tc.id, SeasonYear: tc.season, EventStatus: 3, ShareURL: "https://www.nba.com/game/" + tc.id})
			if tc.unavailable {
				require.ErrorIs(t, out.Error, ErrBoxScoreStatsUnavailable)
				require.Empty(t, out.Output)
				return
			}
			require.NoError(t, out.Error)
			meaningful := false
			for _, row := range out.Output {
				valid, positive := check(row)
				require.True(t, valid)
				meaningful = meaningful || positive
			}
			require.True(t, meaningful)
		})
	}
}
