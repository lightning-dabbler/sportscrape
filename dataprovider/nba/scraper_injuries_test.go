//go:build integration

package nba

import (
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/lightning-dabbler/sportscrape/runner"
	"github.com/stretchr/testify/require"
)

func TestInjuriesScraper(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping NBA injury scraper integration tests in short mode because they download live reports and schedules from NBA.com")
	}
	run := func(t *testing.T, options ...InjuriesScraperOption) []model.Injury {
		t.Helper()
		s := NewInjuriesScraper(options...)
		s.Timeout = 30 * time.Second
		rows, err := runner.NewMatchupRunner(runner.MatchupRunnerConfig[model.Injury]{Scraper: s}).Run()
		require.NoError(t, err)
		type key struct {
			event, team, name string
			timestamp         time.Time
		}
		seen := map[key]bool{}
		for _, r := range rows {
			require.NotEmpty(t, r.EventID)
			require.False(t, r.EventTime.IsZero())
			k := key{r.EventID, r.Team, r.PlayerName, r.ReportTimestamp}
			require.False(t, seen[k], k)
			seen[k] = true
			require.NotEmpty(t, r.PlayerName)
			require.NotEmpty(t, r.RawPlayerName)
			require.NotEmpty(t, r.CurrentStatus)
			require.NotEmpty(t, r.RawReason)
			require.NotEmpty(t, r.SeasonYear)
			require.NotEmpty(t, r.SeasonType)
			require.NotZero(t, r.HomeTeamID)
			require.NotZero(t, r.AwayTeamID)
			require.Contains(t, []int64{r.HomeTeamID, r.AwayTeamID}, r.TeamID)
			require.False(t, r.ReportTimestamp.IsZero())
		}
		return rows
	}
	t.Run("latest", func(t *testing.T) {
		rows := run(t, WithInjuriesLatest())
		// An all-notice report legitimately produces zero rows.
		for _, r := range rows {
			require.Equal(t, rows[0].ReportTimestamp, r.ReportTimestamp)
		}
	})
	t.Run("publication date", func(t *testing.T) {
		rows := run(t, WithInjuriesDate("2025-06-05"))
		require.Len(t, rows, 96)
		var snapshots int
		for _, r := range rows {
			require.Equal(t, "2025-06-05", r.ReportTimestamp.In(eastern).Format(time.DateOnly))
			require.Equal(t, "modern", r.ReportFormat)
			require.Equal(t, "0042400401", r.EventID)
			if r.PlayerName == "Tony Bradley" {
				snapshots++
			}
		}
		require.Equal(t, 24, snapshots)
	})
	t.Run("legacy range", func(t *testing.T) {
		rows := run(t, WithInjuriesDate("2018-12-17"), WithInjuriesEndDate("2018-12-18"))
		require.Len(t, rows, 550)
		var rivers int
		for _, r := range rows {
			require.Equal(t, "legacy", r.ReportFormat)
			if r.PlayerName == "Austin Rivers" {
				rivers++
			}
		}
		require.Equal(t, 5, rivers)
	})
	t.Run("previous reason layout", func(t *testing.T) {
		rows := run(t, WithInjuriesDate("2019-12-17"))
		require.NotEmpty(t, rows)
		for _, r := range rows {
			require.Equal(t, "transitional", r.ReportFormat)
		}
	})
}
